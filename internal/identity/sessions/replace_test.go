// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sessions_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
)

// replaceHarness is identity's core that records the audit log and whose
// realtime connections were told to end (WithSessionsEnded).
type replaceHarness struct {
	*identitytest.Stack
	log   *audittest.Recorder
	ended *[]uuid.UUID
}

func newReplaceHarness(t *testing.T) *replaceHarness {
	t.Helper()
	log, ended := &audittest.Recorder{}, &[]uuid.UUID{}
	stack := identitytest.NewStack(t, identity.WithAudit(log),
		identity.WithSessionsEnded(func(_ context.Context, user uuid.UUID) { *ended = append(*ended, user) }))
	return &replaceHarness{Stack: stack, log: log, ended: ended}
}

// live are the ids of user's live sessions.
func (h *replaceHarness) live(user uuid.UUID) []uuid.UUID {
	h.T.Helper()
	all, err := h.Store.SessionsOfUser(context.Background(), user, h.Now, time.Time{})
	if err != nil {
		h.T.Fatal(err)
	}
	ids := make([]uuid.UUID, len(all))
	for i, s := range all {
		ids[i] = s.ID
	}
	return ids
}

// replacedBy reports whether the audit log has old's end by the sign-in of
// signedIn.
func (h *replaceHarness) replacedBy(old uuid.UUID, signedIn identity.SignedIn) bool {
	return slices.ContainsFunc(h.log.Entries(), func(e audit.Entry) bool {
		return e.Action == audit.SessionRevoked && e.Target == identity.SessionTarget(old) &&
			e.Actor == signedIn.User.ID && e.Details["replacedBy"] == signedIn.SessionID.String()
	})
}

// A passkey sign-in in a browser that holds a session ends it: audited,
// its realtime connections told, and the account keeps one live session.
func TestAPasskeySignInEndsTheBrowsersSession(t *testing.T) {
	h := newReplaceHarness(t)
	invite, _ := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	first, credentialID := h.Register(invite.Link, "Bob")
	again, err := h.LoginIn(h.As(first.Token), credentialID, first.User.Handle)
	if err != nil {
		t.Fatal(err)
	}
	if live := h.live(first.User.ID); !slices.Equal(live, []uuid.UUID{again.SessionID}) {
		t.Errorf("live sessions %v, want only %v", live, again.SessionID)
	}
	if !h.replacedBy(first.SessionID, again) {
		t.Errorf("the end was not audited: %+v", h.log.Entries())
	}
	if !slices.Equal(*h.ended, []uuid.UUID{first.User.ID}) {
		t.Errorf("realtime told of %v, want %v", *h.ended, first.User.ID)
	}
}

// Joining by invitation in a browser where someone else is signed in ends
// that person's session there, and only that one.
func TestJoiningEndsOnlyTheSessionTheBrowserHeld(t *testing.T) {
	h := newReplaceHarness(t)
	adaInvite, _ := h.Invitations.Bootstrap(context.Background(), "ada@example.org", identity.RoleAdmin)
	ada, adaKey := h.Register(adaInvite.Link, "Ada")
	elsewhere, err := h.Login(adaKey, ada.User.Handle)
	if err != nil {
		t.Fatal(err)
	}
	invite, _ := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	start, err := h.Accounts.BeginRegistration(context.Background(), h.Token(invite.Link), "Bob", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := h.FinishIn(h.As(ada.Token), start)
	if err != nil {
		t.Fatal(err)
	}
	if live := h.live(ada.User.ID); !slices.Equal(live, []uuid.UUID{elsewhere.SessionID}) {
		t.Errorf("ada's live sessions %v, want only the other browser's %v", live, elsewhere.SessionID)
	}
	if live := h.live(bob.User.ID); !slices.Equal(live, []uuid.UUID{bob.SessionID}) {
		t.Errorf("bob's live sessions %v", live)
	}
	if !h.replacedBy(ada.SessionID, bob) || !slices.Equal(*h.ended, []uuid.UUID{ada.User.ID}) {
		t.Errorf("audit %+v, realtime told of %v", h.log.Entries(), *h.ended)
	}
}

// An API key is no browser: a sign-in with one in the request ends no
// session.
func TestASignInWithAnAPIKeyEndsNothing(t *testing.T) {
	h := newReplaceHarness(t)
	invite, _ := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	first, credentialID := h.Register(invite.Link, "Bob")
	issued, err := keys.New(h.Service, h.Store).CreateMyAPIKey(h.As(first.Token), identity.NewAPIKey{Name: "CI", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	viaKey, err := h.AsKey(issued.Token)
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.LoginIn(viaKey, credentialID, first.User.Handle)
	if err != nil {
		t.Fatal(err)
	}
	if live := h.live(first.User.ID); len(live) != 2 || len(*h.ended) != 0 || again.Replaced.SessionID != (uuid.UUID{}) {
		t.Errorf("live %v, realtime told of %v, replaced %+v; want both sessions kept", live, *h.ended, again.Replaced)
	}
}

// A held session that ended meanwhile (signed out in another tab) does not
// fail the sign-in, and nothing is ended twice.
func TestASignInWhoseHeldSessionEndedMeanwhileSucceeds(t *testing.T) {
	h := newReplaceHarness(t)
	invite, _ := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	first, credentialID := h.Register(invite.Link, "Bob")
	held := h.As(first.Token)
	if err := sessions.New(h.Service, h.Store).Logout(h.As(first.Token)); err != nil {
		t.Fatal(err)
	}
	*h.ended = nil
	again, err := h.LoginIn(held, credentialID, first.User.Handle)
	if err != nil {
		t.Fatalf("sign-in after the held session ended: %v", err)
	}
	if again.Replaced.SessionID != (uuid.UUID{}) || len(*h.ended) != 0 || h.replacedBy(first.SessionID, again) {
		t.Errorf("an ended session ended again: %+v, %v", again.Replaced, *h.ended)
	}
}
