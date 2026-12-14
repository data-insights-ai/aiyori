// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/bds421/rho-kit/security/v2/apikey"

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
	spendAttempts(t, h)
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

// Each invitation keeps its own schedule: a bulk invitation whose mails
// fail spends one attempt of each per round, not one per invitation in
// the batch, and none is tried again before its backoff.
func TestEachInvitationMailHasItsOwnSchedule(t *testing.T) {
	h := identitytest.NewStack(t)
	asAda := h.As(h.Admin().Token)
	h.Mail.SendWith(nil) // the test runs the job itself
	h.Mail.Fails = true
	var bulk []invitations.InviteRequest
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		bulk = append(bulk, invitations.InviteRequest{Email: name + "@example.org", Role: identity.RoleMember, Mail: true})
	}
	if rows, err := h.Invitations.Invites(asAda, bulk); err != nil || len(rows) != len(bulk) {
		t.Fatalf("bulk: %+v, %v", rows, err)
	}
	tries := 0
	h.Mail.Sending = func(string) error { tries++; return nil }
	err := h.Invitations.SendMails(t.Context())
	if err != nil || tries != len(bulk) {
		t.Fatalf("round: %v, %d tries", err, tries)
	}
	err = h.Invitations.SendMails(t.Context())
	if err != nil || tries != len(bulk) {
		t.Fatalf("a mail was tried again before its backoff: %v, %d tries", err, tries)
	}
	list, err := h.Invitations.ListInvites(asAda)
	if err != nil || len(list) != len(bulk) {
		t.Fatalf("pending %+v, %v", list, err)
	}
	for _, i := range list {
		if i.MailState != identity.MailSending || i.MailAttempts != 1 || i.MailNextAt == nil || !i.MailNextAt.After(h.Now) {
			t.Errorf("%s: %s after %d attempts, next %v; want one attempt and a later one", i.Email, i.MailState, i.MailAttempts, i.MailNextAt)
		}
	}
}

// An address the mail server refuses is not tried again: the mail failed
// at once, audited as refused.
func TestARefusedInvitationMailIsNotTriedAgain(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	asAda := h.As(h.Admin().Token)
	h.Mail.SendWith(nil)
	h.Mail.Sending = func(string) error { return fmt.Errorf("%w: 550 no such user", identity.ErrNoRecipient) }
	if _, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "x@example.org", Role: identity.RoleMember, Mail: true}}); err != nil {
		t.Fatal(err)
	}
	_ = h.Invitations.SendMails(t.Context())
	list, err := h.Invitations.ListInvites(asAda)
	if err != nil || len(list) != 1 || list[0].MailState != identity.MailFailed || list[0].MailAttempts != 1 {
		t.Fatalf("pending %+v, %v; want failed after one attempt", list, err)
	}
	if e := log.Last(t); e.Action != audit.AccountMailFailed || e.Details["reason"] != "refused" {
		t.Errorf("audit %+v, want the refusal", e)
	}
}

// A mail still to go when its invitation expired is not sent with a dead
// link: it failed, audited as expired.
func TestAnExpiredInvitationMailFails(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	asAda := h.As(h.Admin().Token)
	h.Mail.SendWith(nil)
	rows, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "x@example.org", Role: identity.RoleMember, Mail: true}})
	if err != nil {
		t.Fatal(err)
	}
	h.Advance(rows[0].Issued.Invite.ExpiresAt.Sub(h.Now))
	err = h.Invitations.SendMails(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if h.Mail.InvitationLink("x@example.org") != "" {
		t.Error("an expired invitation was mailed")
	}
	i, err := h.Store.InviteByID(t.Context(), rows[0].Issued.Invite.ID)
	if err != nil || i.MailState != identity.MailFailed {
		t.Errorf("invitation %+v, %v; want its mail failed", i, err)
	}
	if e := log.Last(t); e.Action != audit.AccountMailFailed || e.Details["reason"] != "expired" {
		t.Errorf("audit %+v, want the expiry", e)
	}
}

// On a server whose mail went away, a mail still to go does not stay
// "sending": the task at start fails it, audited; listing changes nothing.
func TestWithoutAMailServerQueuedMailsFail(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	asAda := h.As(h.Admin().Token)
	h.Mail.SendWith(nil)
	if _, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "x@example.org", Role: identity.RoleMember, Mail: true}}); err != nil {
		t.Fatal(err)
	}
	h.Service.SetAccountMail(nil)
	before := len(log.Entries())
	list, err := h.Invitations.ListInvites(asAda)
	if err != nil || len(list) != 1 || list[0].MailState != identity.MailSending || len(log.Entries()) != before {
		t.Fatalf("listing wrote: %+v, %v, audit %v", list, err, log.Actions())
	}
	err = h.Invitations.FailQueuedMails(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	list, err = h.Invitations.ListInvites(asAda)
	if err != nil || len(list) != 1 || list[0].MailState != identity.MailFailed {
		t.Fatalf("pending %+v, %v; want the mail failed", list, err)
	}
	if e := log.Last(t); e.Action != audit.AccountMailFailed || e.Details["reason"] != "no_mail_server" {
		t.Errorf("audit %+v, want no mail server", e)
	}
}

// A resend while the mail is under way voids the link that goes: the
// send cannot settle the invitation, its link never works, and the next
// mail carries a link that does.
func TestAResendDuringASendVoidsItsLink(t *testing.T) {
	h := identitytest.NewStack(t)
	asAda := h.As(h.Admin().Token)
	h.Mail.SendWith(nil)
	rows, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "bob@example.org", Role: identity.RoleMember, Mail: true}})
	if err != nil {
		t.Fatal(err)
	}
	id := rows[0].Issued.Invite.ID
	var resent []error
	var first string // the link of the send the resend overtook
	h.Mail.Sending = func(string) error {
		switch len(resent) {
		case 0: // the first send: an admin resends meanwhile
			_, err := h.Invitations.ResendMail(asAda, id)
			resent = append(resent, err)
		case 1: // the second send: the first one's link has arrived
			first = h.Mail.InvitationLink("bob@example.org")
			resent = append(resent, nil)
		}
		return nil
	}
	err = h.Invitations.SendMails(t.Context())
	if err != nil || len(resent) != 2 || resent[0] != nil || first == "" {
		t.Fatalf("round %v, resend %v, first link %q", err, resent, first)
	}
	if usable(t, h, first) {
		t.Error("the link of the send the resend overtook works")
	}
	if !usable(t, h, h.Mail.InvitationLink("bob@example.org")) {
		t.Error("the mail after the resend carries a link that does not work")
	}
	i, err := h.Store.InviteByID(t.Context(), id)
	if err != nil || i.MailState != identity.MailSent {
		t.Errorf("invitation %+v, %v; want its mail sent", i, err)
	}
}

// A resend gives the invitation a token nobody holds: the link mailed
// before stops working at once, before the new mail goes.
func TestAResendVoidsTheLinkMailedBefore(t *testing.T) {
	h := identitytest.NewStack(t)
	asAda := h.As(h.Admin().Token)
	rows, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "bob@example.org", Role: identity.RoleMember, Mail: true}})
	if err != nil {
		t.Fatal(err)
	}
	old := h.Mail.InvitationLink("bob@example.org")
	if !usable(t, h, old) {
		t.Fatal("the mailed link does not work")
	}
	h.Mail.SendWith(nil) // the new mail has not gone yet
	_, err = h.Invitations.ResendMail(asAda, rows[0].Issued.Invite.ID)
	if err != nil {
		t.Fatal(err)
	}
	if usable(t, h, old) {
		t.Error("the link mailed before still works after the resend")
	}
}

// usable reports whether the invitation link's token finds a pending
// invitation.
func usable(t *testing.T, h *identitytest.Stack, link string) bool {
	t.Helper()
	if link == "" {
		return false
	}
	sum := apikey.Hash(h.Token(link))
	_, err := h.Store.InviteByTokenHash(t.Context(), sum[:])
	if err != nil && !errors.Is(err, identity.ErrNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

// The job's deadline never cuts a mail short: a job with less time left
// than a mail may take leases none, and a job canceled during a send
// still has the mail go and its outcome stored.
func TestTheJobsDeadlineDoesNotCutAMail(t *testing.T) {
	h := identitytest.NewStack(t)
	asAda := h.As(h.Admin().Token)
	h.Mail.SendWith(nil)
	rows, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "bob@example.org", Role: identity.RoleMember, Mail: true}})
	if err != nil {
		t.Fatal(err)
	}
	short, cancelShort := context.WithTimeout(t.Context(), invitations.MailTimeout/2)
	defer cancelShort()
	err = h.Invitations.SendMails(short)
	if err != nil || h.Mail.InvitationLink("bob@example.org") != "" {
		t.Fatalf("a job without the time for a mail leased one: %v", err)
	}
	job, cancelJob := context.WithCancel(t.Context())
	h.Mail.Sending = func(string) error {
		cancelJob() // the job's time ends while the mail goes
		return nil
	}
	err = h.Invitations.SendMails(job)
	if err != nil {
		t.Fatal(err)
	}
	i, err := h.Store.InviteByID(t.Context(), rows[0].Issued.Invite.ID)
	if err != nil || i.MailState != identity.MailSent || i.MailAttempts != 0 {
		t.Errorf("invitation %+v, %v; want the mail sent, no failed attempt", i, err)
	}
}

// spendAttempts runs the job until the failing mail's attempts are spent,
// each after its backoff and none before it.
func spendAttempts(t *testing.T, h *identitytest.Stack) {
	t.Helper()
	tries := 0
	h.Mail.Sending = func(string) error { tries++; return nil }
	defer func() { h.Mail.Sending = nil }()
	for attempt := 1; attempt <= identitytest.InviteMailAttempts; attempt++ {
		// A failed send is scheduled, not the job's error: River would run
		// the whole job again.
		if err := h.Mail.Deliver(); err != nil || tries != attempt {
			t.Fatalf("attempt %d: %v after %d tries", attempt, err, tries)
		}
		if err := h.Mail.Deliver(); err != nil || tries != attempt {
			t.Fatalf("attempt %d was tried again before its backoff: %v", attempt, err)
		}
		h.Advance(invitations.MailPolicy.MaxDelay)
	}
	if err := h.Mail.Deliver(); err != nil || tries != identitytest.InviteMailAttempts {
		t.Fatalf("the spent mail was tried again: %v, %d tries", err, tries)
	}
}
