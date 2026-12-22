// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

const issuer = "https://login.example.org"

// signOnHarness is identity's core with single sign-on, a provider and its
// admin.
type signOnHarness struct {
	*identitytest.Stack
	signOns  *signon.Service
	flow     *signontest.SignOnFlow
	log      *audittest.Recorder
	admin    context.Context
	provider signon.SignOnProvider
	// ended are the accounts whose sessions ended, in order (WithSessionsEnded).
	ended *[]uuid.UUID
	// readable are the channels and who reads them, for inviting a guest
	// (guest).
	readable identitytest.Readable
}

func newSignOnHarness(t *testing.T, opts ...signon.Option) *signOnHarness {
	t.Helper()
	flow := &signontest.SignOnFlow{Person: signon.SignOnAnswer{Subject: "sub-1", Email: "carol@example.org", EmailVerified: true, Name: "Carol"}}
	log := &audittest.Recorder{}
	ended := &[]uuid.UUID{}
	readable := identitytest.Readable{}
	stack := identitytest.NewStack(t, identity.WithAudit(log), identity.WithChannels(readable),
		identity.WithSessionsEnded(func(_ context.Context, user uuid.UUID) { *ended = append(*ended, user) }))
	s := &signOnHarness{Stack: stack, flow: flow, log: log, ended: ended, readable: readable,
		signOns: signon.New(stack.Service, stack.Store, append([]signon.Option{signon.WithFlow(flow, signontest.Secrets{})}, opts...)...)}
	s.admin = s.As(s.Admin().Token)
	p, err := s.signOns.CreateSignOnProvider(s.admin, signon.SignOnProviderChange{
		Name: new("Example SSO"), Issuer: new(issuer), ClientID: new("aiyori"), ClientSecret: new("s3cret"),
	})
	if err != nil {
		t.Fatal(err)
	}
	s.provider = p
	return s
}

// signUpFor lets the provider sign up the domains.
func (s *signOnHarness) signUpFor(domains ...string) {
	s.T.Helper()
	p, err := s.signOns.UpdateSignOnProvider(s.admin, s.provider.ID, signon.SignOnProviderChange{SignUpDomains: &domains})
	if err != nil {
		s.T.Fatal(err)
	}
	s.provider = p
}

// endedFor reports whether events hold session.ended for user, on the
// user's own topic.
func endedFor(events []identity.Event, user uuid.UUID) bool {
	return slices.Contains(events, identity.Event{Type: identity.SessionEnded, Topic: identity.UserTopic(user), UserID: user})
}

// signOn runs a sign-on from start to callback.
func (s *signOnHarness) signOn(ctx context.Context, start signon.SignOnStart) (signon.SignOnOutcome, error) {
	s.T.Helper()
	if _, err := s.signOns.StartSignOn(ctx, nil, s.provider.ID, start); err != nil {
		return signon.SignOnOutcome{}, err
	}
	return s.signOns.FinishSignOn(context.Background(), nil, "Firefox")
}

func TestAProviderSecretIsSealedAndOpenedOnlyForTheFlow(t *testing.T) {
	s := newSignOnHarness(t)
	if string(s.provider.SealedSecret) == "s3cret" || !s.provider.HasSecret() {
		t.Fatalf("secret stored as %q", s.provider.SealedSecret)
	}
	_, _ = s.signOn(context.Background(), signon.SignOnStart{})
	callback := "https://chat.example/api/v1/sign-on/providers/" + s.provider.ID.String() + "/callback"
	if len(s.flow.Clients) != 1 || s.flow.Clients[0].ClientSecret != "s3cret" || s.flow.Clients[0].RedirectURL != callback {
		t.Fatalf("the flow got %+v", s.flow.Clients)
	}
	for _, e := range s.log.Entries() {
		for _, v := range e.Details {
			if v == "s3cret" {
				t.Fatalf("the secret reached the audit log: %+v", e)
			}
		}
	}
	public, err := s.signOns.PublicSignOn(context.Background())
	if err != nil || len(public.Providers) != 1 || public.Providers[0].Issuer != "" || public.Providers[0].HasSecret() {
		t.Fatalf("public sign-on %+v, %v", public, err)
	}
}

func TestProvidersAreAdminsAndAddingOneNeedsASession(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.As(s.Member().Token)
	if _, err := s.signOns.SignOnProviders(bob); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("a member listed providers: %v", err)
	}
	key := identity.Principal{UserID: uuid.New(), Role: identity.RoleAdmin, KeyID: uuid.New(), Scopes: []string{identity.ScopeIdentityAdminWrite}}
	keyed := identity.WithPrincipal(context.Background(), key.ForOperation(identity.ScopeIdentityWrite))
	_, err := s.signOns.CreateSignOnProvider(keyed, signon.SignOnProviderChange{Name: new("x"), Issuer: new(issuer), ClientID: new("y")})
	if !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("an admin key added a provider: %v", err)
	}
	_, err = s.signOns.CreateSignOnProvider(s.admin, signon.SignOnProviderChange{Name: new("x"), Issuer: new("http://plain.example"), ClientID: new("y")})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("an http issuer: %v", err)
	}
	_, err = s.signOns.CreateSignOnProvider(s.admin, signon.SignOnProviderChange{Name: new("Again"), Issuer: new(issuer), ClientID: new("aiyori")})
	if !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the same issuer and client twice: %v", err)
	}
	if err := s.signOns.DeleteSignOnProvider(keyed, s.provider.ID); err != nil {
		t.Fatalf("an admin key removes a provider: %v", err)
	}
	admin, _ := identity.PrincipalFrom(s.admin)
	events := s.Store.Events()
	if !slices.Contains(events, identity.Event{Type: identity.SignOnChanged, Topic: identity.UserTopic(admin.UserID), UserID: admin.UserID}) {
		t.Errorf("the admins' pages hear nothing of the providers: %+v", events)
	}
}

func TestNobodyGetsAnAccountUnlessTheRulesSaySo(t *testing.T) {
	s := newSignOnHarness(t)
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnUnknown) {
		t.Fatalf("sign-up while off: %v", err)
	}
	s.signUpFor("Example.org")
	s.flow.Person.EmailVerified = false
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnUnverified) {
		t.Fatalf("an unverified address: %v", err)
	}
	s.flow.Person.EmailVerified = true
	out, err := s.signOn(context.Background(), signon.SignOnStart{RedirectTo: "/channels"})
	if err != nil || out.SignedIn == nil || out.SignedIn.User.Role != identity.RoleMember ||
		out.SignedIn.User.DisplayName != "Carol" || out.RedirectTo != "/channels" {
		t.Fatalf("sign-up: %+v, %v", out, err)
	}
	again, err := s.signOn(context.Background(), signon.SignOnStart{})
	if err != nil || again.SignedIn.User.ID != out.SignedIn.User.ID {
		t.Fatalf("second sign-in: %+v, %v", again, err)
	}
}

func TestAnAddressNeverLinks(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.Member() // bob@example.org
	s.signUpFor("example.org")
	s.flow.Person.Email = "Bob@example.org"
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnUnknown) {
		t.Fatalf("an address of an account signed in: %v", err)
	}
	if links, _ := s.signOns.SignOnLinks(s.As(bob.Token)); len(links) != 0 {
		t.Fatalf("bob was linked: %+v", links)
	}
}

func TestASignedInPersonLinksAndADisabledOneCannotSignIn(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.Member()
	bobCtx := s.As(bob.Token)
	if _, err := s.signOns.StartSignOnLink(bobCtx, nil, s.provider.ID); err != nil {
		t.Fatal(err)
	}
	out, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox")
	if err != nil || !out.Linked || out.SignedIn != nil || out.RedirectTo != signon.LinkReturn {
		t.Fatalf("link: %+v, %v", out, err)
	}
	signedIn, err := s.signOn(context.Background(), signon.SignOnStart{})
	if err != nil || signedIn.SignedIn.User.ID != bob.User.ID {
		t.Fatalf("sign-in through the link: %+v, %v", signedIn, err)
	}
	if _, err := s.Accounts.DisableUser(s.admin, bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnRefused) {
		t.Fatalf("a disabled account signed in: %v", err)
	}
	if last := s.log.Entries()[len(s.log.Entries())-1]; last.Action != audit.SessionSignInFailed || last.Details["reason"] != "refused" {
		t.Fatalf("the refusal was not audited: %+v", last)
	}
}

func TestALinkTakenByAnotherAccountAndAnEndedSessionAreRefused(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.Member()
	link := func(ctx context.Context) error {
		if _, err := s.signOns.StartSignOnLink(ctx, nil, s.provider.ID); err != nil {
			return err
		}
		_, err := s.signOns.FinishSignOn(context.Background(), nil, "")
		return err
	}
	if err := link(s.admin); err != nil {
		t.Fatal(err)
	}
	if err := link(s.As(bob.Token)); !errors.Is(err, identity.ErrSignOnTaken) {
		t.Fatalf("a second account took the link: %v", err)
	}
	s.flow.Person.Subject = "sub-2"
	bobCtx := s.As(bob.Token)
	if _, err := s.signOns.StartSignOnLink(bobCtx, nil, s.provider.ID); err != nil {
		t.Fatal(err)
	}
	if err := sessions.New(s.Service, s.Store).Logout(bobCtx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.signOns.FinishSignOn(context.Background(), nil, ""); !errors.Is(err, identity.ErrSignOnRefused) {
		t.Fatalf("a link from an ended session: %v", err)
	}
}

func TestAnInvitationCreatesTheAccountWithTheProvider(t *testing.T) {
	s := newSignOnHarness(t)
	issued, err := s.Invitations.Invite(s.admin, "dave@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.signOn(context.Background(), signon.SignOnStart{InviteToken: s.Token(issued.Link), DisplayName: "Dave\u2067"})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("a name with a direction isolate: %v", err)
	}
	out, err := s.signOn(context.Background(), signon.SignOnStart{InviteToken: s.Token(issued.Link), DisplayName: "Dave"})
	if err != nil || out.SignedIn.User.Email != "dave@example.org" || out.SignedIn.User.DisplayName != "Dave" {
		t.Fatalf("invitation: %+v, %v", out, err)
	}
	if _, err := s.signOn(context.Background(), signon.SignOnStart{InviteToken: s.Token(issued.Link)}); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Fatalf("an invitation used twice: %v", err)
	}
}

func TestTheLastWayInStays(t *testing.T) {
	s := newSignOnHarness(t)
	s.signUpFor("example.org")
	out, err := s.signOn(context.Background(), signon.SignOnStart{})
	if err != nil {
		t.Fatal(err)
	}
	carol := s.As(out.SignedIn.Token)
	links, _ := s.signOns.SignOnLinks(carol)
	if err := s.signOns.Unlink(carol, links[0].ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the only way in was removed: %v", err)
	}
	if err := s.signOns.Unlink(carol, uuid.New()); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("an unknown link: %v", err)
	}
}

func TestAFailedFlowIsAudited(t *testing.T) {
	s := newSignOnHarness(t)
	s.flow.Fail = true
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnFailed) {
		t.Fatalf("a failed flow: %v", err)
	}
	if last := s.log.Entries()[len(s.log.Entries())-1]; last.Action != audit.SessionSignInFailed || last.Outcome != audit.OutcomeFailure {
		t.Fatalf("not audited: %+v", last)
	}
}

// adminBySignOn has an admin invitation accepted with the provider: an
// admin without a passkey.
func (s *signOnHarness) adminBySignOn() context.Context {
	s.T.Helper()
	invite, err := s.Invitations.Invite(s.admin, "grace@example.org", identity.RoleAdmin)
	if err != nil {
		s.T.Fatal(err)
	}
	s.flow.Person.Subject, s.flow.Person.Email = "sub-grace", "grace@example.org"
	out, err := s.signOn(context.Background(), signon.SignOnStart{InviteToken: s.Token(invite.Link), Fresh: true})
	if err != nil || out.SignedIn == nil || out.SignedIn.User.Role != identity.RoleAdmin {
		s.T.Fatalf("grace: %+v, %v", out, err)
	}
	return s.As(out.SignedIn.Token)
}

func TestSSOOnlyNeedsAnEmergencyAccountWithAPasskey(t *testing.T) {
	s := newSignOnHarness(t)
	grace := s.adminBySignOn()
	ada, err := identity.PrincipalFrom(s.admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accounts.DisableUser(grace, ada.UserID); err != nil {
		t.Fatal(err)
	}
	_, err = s.signOns.UpdateSignOnRules(grace, identity.SignOnRules{SSOOnly: true})
	if !errors.Is(err, waysin.ErrNoEmergencyAccess) || !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("SSO only with no admin passkey left: %v", err)
	}
	if rules, _ := s.signOns.SignOnRules(grace); rules.SSOOnly {
		t.Fatal("the refused rule was stored")
	}
	if _, err := s.signOns.UpdateSignOnRules(grace, identity.SignOnRules{}); err != nil {
		t.Fatalf("other rules need no passkey: %v", err)
	}
}

func TestUnderSSOOnlyAMembersPasskeysAreNoWayIn(t *testing.T) {
	s := newSignOnHarness(t)
	invite, _ := s.Invitations.Invite(s.admin, "erin@example.org", identity.RoleMember)
	erin, _ := s.Register(invite.Link, "Erin")
	asErin := s.As(erin.Token)
	s.flow.Person.Subject, s.flow.Person.Email = "sub-erin", "erin@example.org"
	if _, err := s.signOns.StartSignOnLink(asErin, nil, s.provider.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox"); err != nil {
		t.Fatal(err)
	}
	links, _ := s.signOns.SignOnLinks(asErin)
	s.ssoOnly()
	if passkeys, _ := s.Store.PasskeysOfUser(t.Context(), erin.User.ID); len(passkeys) != 0 {
		t.Fatalf("a member kept %d passkeys", len(passkeys))
	}
	if err := s.signOns.Unlink(asErin, links[0].ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("a member removed their only working way in: %v", err)
	}
}

// ssoOnly names the first admin the emergency account and turns "SSO
// only" on.
func (s *signOnHarness) ssoOnly() {
	s.T.Helper()
	ada, err := identity.PrincipalFrom(s.admin)
	if err != nil {
		s.T.Fatal(err)
	}
	if _, err := emergency.New(s.Service, s.Store).Set(s.admin, []uuid.UUID{ada.UserID}); err != nil {
		s.T.Fatal(err)
	}
	if _, err := s.signOns.UpdateSignOnRules(s.admin, identity.SignOnRules{SSOOnly: true}); err != nil {
		s.T.Fatal(err)
	}
}

// Before a provider goes, an admin learns its links and the people whose
// only way in one of them is: Bob keeps his passkey, Carol has only the
// link.
func TestAProvidersRemovalIsCountedBeforehand(t *testing.T) {
	s := newSignOnHarness(t)
	s.linkBob()
	s.flow.Person.Subject = "sub-carol"
	s.signUpFor("example.org")
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); err != nil {
		t.Fatal(err)
	}
	r, err := s.signOns.SignOnProviderRemoval(s.admin, s.provider.ID)
	if err != nil || r.Links != 2 || r.PeopleWithoutWayIn != 1 {
		t.Fatalf("removal %+v, %v", r, err)
	}
	if _, err := s.signOns.SignOnProviderRemoval(s.As(s.Member().Token), s.provider.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("a member read the removal: %v", err)
	}
	if _, err := s.signOns.SignOnProviderRemoval(s.admin, uuid.New()); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("an unknown provider: %v", err)
	}
}

// guest registers a guest whom the admin invites to a channel the admin
// reads, and links them to the flow's person with subject, so they sign
// in through the provider.
func (s *signOnHarness) guest(subject string) identity.SignedIn {
	s.T.Helper()
	admin := s.Admin()
	channel := uuid.New()
	s.readable[channel] = []uuid.UUID{admin.User.ID}
	guest := s.Guest(admin.Token, 30, channel)
	s.flow.Person.Subject = subject
	if _, err := s.signOns.StartSignOnLink(s.As(guest.Token), nil, s.provider.ID); err != nil {
		s.T.Fatal(err)
	}
	if _, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox"); err != nil {
		s.T.Fatal(err)
	}
	return guest
}

// A sign-in replaces the browser's cookie, so it ends the session the
// browser held at the start: the provider's redirect does not carry the
// SameSite=Strict cookie, the start does.
func TestSigningInAgainEndsTheBrowsersSession(t *testing.T) {
	s := newSignOnHarness(t)
	s.signUpFor("example.org")
	first, err := s.signOn(context.Background(), signon.SignOnStart{})
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.signOn(s.As(first.SignedIn.Token), signon.SignOnStart{})
	if err != nil {
		t.Fatal(err)
	}
	user := first.SignedIn.User.ID
	live, err := s.Store.SessionsOfUser(context.Background(), user, s.Now, time.Time{})
	if err != nil || len(live) != 1 || live[0].ID != again.SignedIn.SessionID {
		t.Fatalf("live sessions after signing in again: %+v, %v; want only %v", live, err, again.SignedIn.SessionID)
	}
	if !endedFor(s.Store.Events(), user) {
		t.Error("the replaced session's end reached no other tab")
	}
	assertReplaced(t, s, first.SignedIn.SessionID, user, *again.SignedIn)
}

// assertReplaced checks that old, of user, ended by signedIn's sign-in:
// audited, and its realtime connections told to end.
func assertReplaced(t *testing.T, s *signOnHarness, old, user uuid.UUID, signedIn identity.SignedIn) {
	t.Helper()
	audited := slices.ContainsFunc(s.log.Entries(), func(e audit.Entry) bool {
		return e.Action == audit.SessionRevoked && e.Target == identity.SessionTarget(old) && e.Details["replacedBy"] == signedIn.SessionID.String()
	})
	if !audited || !slices.Contains(*s.ended, user) {
		t.Errorf("the end of %v: audited %v, realtime told of %v", old, audited, *s.ended)
	}
}

// Accepting an invitation by single sign-on in a browser where someone is
// signed in ends that session there, and only that one.
func TestAnInvitationBySignOnEndsTheBrowsersSession(t *testing.T) {
	s := newSignOnHarness(t)
	issued, err := s.Invitations.Invite(s.admin, "dave@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	bob := s.Member()
	out, err := s.signOn(s.As(bob.Token), signon.SignOnStart{InviteToken: s.Token(issued.Link), DisplayName: "Dave"})
	if err != nil {
		t.Fatal(err)
	}
	if live, _ := s.Store.SessionsOfUser(context.Background(), bob.User.ID, s.Now, time.Time{}); len(live) != 0 {
		t.Errorf("bob's session in this browser lives on: %+v", live)
	}
	if live, _ := s.Store.SessionsOfUser(context.Background(), out.SignedIn.User.ID, s.Now, time.Time{}); len(live) != 1 {
		t.Errorf("dave's live sessions: %+v", live)
	}
	admin, _ := identity.PrincipalFrom(s.admin)
	if live, _ := s.Store.SessionsOfUser(context.Background(), admin.UserID, s.Now, time.Time{}); len(live) != 1 {
		t.Errorf("the admin's session in another browser ended: %+v", live)
	}
	assertReplaced(t, s, bob.SessionID, bob.User.ID, *out.SignedIn)
}

// The page a sign-on returns to is a path of Aiyori's own: the SAML flow
// hands back what the start stored, so another target would send the
// browser off to another site once it is signed in.
func TestASignOnReturnsOnlyToAPathOfItsOwn(t *testing.T) {
	s := newSignOnHarness(t)
	for _, target := range []string{
		"//evil.example", "https://evil.example/x", "/\\evil.example", "/%2F%2Fevil.example", " /channels", "channels", "javascript:alert(1)",
	} {
		_, err := s.signOns.StartSignOn(context.Background(), nil, s.provider.ID, signon.SignOnStart{RedirectTo: target})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("redirectTo %q: %v", target, err)
		}
	}
	if _, err := s.signOns.StartSignOn(context.Background(), nil, s.provider.ID, signon.SignOnStart{RedirectTo: "/channels/1?tab=files#top"}); err != nil {
		t.Errorf("a path of its own: %v", err)
	}
}

// Unlinking counts passkeys as ways in, which turning "SSO only" on
// deletes: it holds the rules before anything else (the lock order), so
// one waits for the other.
func TestUnlinkingHoldsTheSignOnRulesFirst(t *testing.T) {
	s := newSignOnHarness(t)
	if _, err := s.signOns.StartSignOnLink(s.admin, nil, s.provider.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox"); err != nil {
		t.Fatal(err)
	}
	links, err := s.signOns.SignOnLinks(s.admin)
	if err != nil || len(links) != 1 {
		t.Fatalf("links %+v, %v", links, err)
	}
	var calls []string
	s.Store.TraceLocks(func(call string) { calls = append(calls, call) })
	if err := s.signOns.Unlink(s.admin, links[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(calls) < 2 || calls[0] != "ShareSignOnRules" || calls[1] != "LockUser" {
		t.Errorf("calls %v, want the rules, then the account, first", calls)
	}
}
