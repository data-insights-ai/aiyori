// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// The request that invites by mail only queues the mail, in its
// transaction: the job sends it after the answer, so no request waits for
// the mail server, and the admins' lists hear of it.
func TestAMailedInvitationIsQueuedNotSent(t *testing.T) {
	h := identitytest.NewStack(t)
	asAda := h.As(h.Admin().Token)
	h.Mail.SendWith(nil) // no worker runs
	rows, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "bob@example.org", Role: identity.RoleMember, Mail: true}})
	if err != nil || rows[0].Err != nil || !rows[0].Issued.Mailed || rows[0].Issued.Invite.MailState != identity.MailSending {
		t.Fatalf("a mailed invitation: %+v, %v", rows, err)
	}
	if h.Mail.InvitationLink("bob@example.org") != "" {
		t.Error("the request mailed the link itself")
	}
	queued := slices.ContainsFunc(h.Store.Events(), func(e identity.Event) bool {
		return e.Type == identity.InviteMailQueued && e.Topic == identity.ServerTopic
	})
	told := slices.ContainsFunc(h.Store.Events(), func(e identity.Event) bool { return e.Type == identity.InvitesChanged })
	if !queued || !told {
		t.Errorf("events %+v, want the job's and the admins'", h.Store.Events())
	}
}

// A mail that fails is tried again by the job until its attempts are
// spent; then the invitation shows it failed, which is audited, and an
// admin sends it again with a new link that works.
func TestAFailedInvitationMailIsShownAndSentAgain(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	asAda := h.As(h.Admin().Token)
	h.Mail.Fails = true
	issued, err := h.Invitations.Invite(asAda, "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	mailed := []invitations.InviteRequest{{Email: "bob@example.org", Role: identity.RoleMember, Mail: true}}
	if issued, err := h.Invitations.Invites(asAda, mailed); err != nil || issued[0].Err != nil {
		t.Fatalf("mailed: %+v, %v", issued, err)
	}
	for attempt := 1; attempt < identitytest.InviteMailAttempts; attempt++ {
		if err := h.Mail.Deliver(); err == nil {
			t.Fatalf("attempt %d: a failed mail did not fail the job", attempt)
		}
	}
	if err := h.Mail.Deliver(); err != nil {
		t.Fatalf("the last attempt has the job tried again: %v", err)
	}
	list, err := h.Invitations.ListInvites(asAda)
	if err != nil || len(list) != 1 || list[0].MailState != identity.MailFailed || list[0].MailAttempts != identitytest.InviteMailAttempts {
		t.Fatalf("pending %+v, %v; want the mail failed", list, err)
	}
	if got := log.Actions(); !slices.Contains(got, audit.AccountMailFailed) {
		t.Errorf("audit %v lacks the failed mail", got)
	}
	if _, err := h.Invitations.ResendMail(asAda, issued.Invite.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("resend of an invitation another one replaced: %v", err)
	}
	h.Mail.Fails = false
	again, err := h.Invitations.ResendMail(asAda, list[0].ID)
	if err != nil || again.MailState != identity.MailSending {
		t.Fatalf("resend: %+v, %v", again, err)
	}
	if got := log.Actions(); got[len(got)-1] != audit.InviteMailResent {
		t.Errorf("audit %v lacks the resend", got)
	}
	link := h.Mail.InvitationLink("bob@example.org")
	if link == "" {
		t.Fatal("no link after the resend")
	}
	if list, _ := h.Invitations.ListInvites(asAda); len(list) != 1 || list[0].MailState != identity.MailSent {
		t.Errorf("pending %+v, want the mail sent", list)
	}
	h.Register(link, "Bob")
}

// Only admins list invitations and send one again, from a session; a
// link that was handed over is not mailed again.
func TestOnlyAdminsListAndResendInvitations(t *testing.T) {
	h := identitytest.NewStack(t)
	admin := h.Admin()
	asAda := h.As(admin.Token)
	handed, err := h.Invitations.Invite(asAda, "carol@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	asBob := h.As(h.Member().Token)
	if _, err := h.Invitations.ListInvites(asBob); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member lists invitations: %v", err)
	}
	if _, err := h.Invitations.ResendMail(asBob, handed.Invite.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member resends: %v", err)
	}
	if _, err := h.Invitations.ResendMail(asAda, handed.Invite.ID); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a handed link mailed: %v", err)
	}
}
