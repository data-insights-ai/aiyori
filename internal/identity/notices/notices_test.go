// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notices_test

import (
	"context"
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/notices"
)

// failed audits the account_mail.failed entries: kind and reason.
func failed(log *audittest.Recorder) []string {
	var out []string
	for _, e := range log.Entries() {
		if e.Action == audit.AccountMailFailed {
			out = append(out, e.Details["mail"]+"/"+e.Details["reason"])
		}
	}
	return out
}

// A notice that went is forgotten; one that fails is tried again with the
// job until the last attempt, then given up and audited; one without a
// recipient is given up at once.
func TestANoticeGoesOrIsGivenUpAndAudited(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	bob := h.Member() // with the notice of his passkey
	part := notices.New(h.Service, h.Store)
	refuse := func(context.Context, identity.Notice) error { return errors.New("the mail server refused") }
	for attempt := 1; attempt < 3; attempt++ {
		if err := part.Send(t.Context(), bob.User.ID, refuse, 3); err == nil {
			t.Fatalf("attempt %d reported no error, so the job would not run again", attempt)
		}
	}
	if got := h.Store.Notices(bob.User.ID); len(got) != 1 || got[0].Attempts != 2 {
		t.Fatalf("after two attempts %+v", got)
	}
	if err := part.Send(t.Context(), bob.User.ID, refuse, 3); err != nil {
		t.Errorf("the last attempt: %v, want it given up", err)
	}
	invite, err := h.Invitations.Bootstrap(t.Context(), "carol@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	carol, _ := h.Register(invite.Link, "Carol")
	var sent []identity.NoticeKind
	if err := part.Send(t.Context(), carol.User.ID, func(_ context.Context, n identity.Notice) error {
		sent = append(sent, n.Kind)
		return nil
	}, 3); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || len(h.Store.Notices(carol.User.ID)) != 0 {
		t.Errorf("sent %v, left %+v", sent, h.Store.Notices(carol.User.ID))
	}
	admin := h.Admin()
	gone := func(context.Context, identity.Notice) error { return identity.ErrNoRecipient }
	if err := part.Send(t.Context(), admin.User.ID, gone, 3); err != nil {
		t.Fatal(err)
	}
	if got := failed(log); len(got) != 2 || got[0] != "passkey_added/send_failed" || got[1] != "passkey_added/no_recipient" {
		t.Errorf("audited %v", got)
	}
	if left := h.Store.Notices(bob.User.ID); len(left) != 0 {
		t.Errorf("a given-up notice stays: %+v", left)
	}
}
