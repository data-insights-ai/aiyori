// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
)

// ssoSession signs the flow's person in with provider session sid and
// returns the session's token.
func (s *signOnHarness) ssoSession(sid string, start signon.SignOnStart) string {
	s.T.Helper()
	s.flow.Person.SID = sid
	out, err := s.signOn(context.Background(), start)
	if err != nil || out.SignedIn == nil {
		s.T.Fatalf("sign-in with %s: %+v, %v", sid, out, err)
	}
	return out.SignedIn.Token
}

// live reports whether a session token still signs in.
func (s *signOnHarness) live(token string) bool {
	_, err := s.Service.Authenticate(context.Background(), token)
	return err == nil
}

func (s *signOnHarness) lastEntry() audit.Entry {
	entries := s.log.Entries()
	return entries[len(entries)-1]
}

func TestAProvidersLogoutEndsOnlyTheSessionsItsLinksStarted(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.linkBob()
	laptop, phone := s.ssoSession("idp-1", signon.SignOnStart{}), s.ssoSession("idp-2", signon.SignOnStart{})
	invite, err := s.Invitations.Invite(s.admin, "carol@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	s.flow.Person.Subject = "sub-2"
	carol := s.ssoSession("idp-3", signon.SignOnStart{InviteToken: s.Token(invite.Link)})

	if err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "logout:sub-1:idp-1"); err != nil {
		t.Fatal(err)
	}
	if s.live(laptop) || !s.live(phone) || !s.live(bob.Token) || !s.live(carol) {
		t.Fatalf("sid and sub: laptop %v, phone %v, passkey %v, carol %v", s.live(laptop), s.live(phone), s.live(bob.Token), s.live(carol))
	}
	if e := s.lastEntry(); e.Action != audit.SignOnLoggedOut || e.Outcome != "" || e.Details["count"] != "1" || e.Details["users"] != bob.User.ID.String() {
		t.Fatalf("the logout was audited as %+v", e)
	}
	if len(*s.ended) != 1 || (*s.ended)[0] != bob.User.ID {
		t.Fatalf("realtime was told of %v, want bob", *s.ended)
	}
	if !endedFor(s.Store.Events(), bob.User.ID) {
		t.Fatalf("the logout wrote no session.ended for bob: %v", s.Store.Events())
	}
	if err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "logout:sub-2:idp-2"); err != nil || !s.live(phone) {
		t.Fatalf("another subject's sid ended bob's session: %v", err)
	}
	err = s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "logout:sub-1:")
	if err != nil || s.live(phone) || !s.live(bob.Token) || !s.live(carol) {
		t.Fatalf("sub alone: %v", err)
	}
	if err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "logout::idp-3"); err != nil || s.live(carol) || !s.live(bob.Token) {
		t.Fatalf("sid alone: %v", err)
	}
}

func TestARefusedLogoutTokenIsAudited(t *testing.T) {
	s := newSignOnHarness(t)
	if err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "logout:sub-1:idp-1"); err != nil {
		t.Fatal(err)
	}
	if e := s.lastEntry(); e.Action != audit.SignOnLoggedOut || e.Details["count"] != "0" {
		t.Fatalf("a logout that ended nothing was audited as %+v", e)
	}
	if err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "logout:sub-1:idp-1"); !errors.Is(err, identity.ErrLogoutReplayed) {
		t.Fatalf("a replay: %v", err)
	}
	if e := s.lastEntry(); e.Outcome != audit.OutcomeFailure || e.Details["reason"] != "replayed" {
		t.Fatalf("the replay was audited as %+v", e)
	}
	err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "forged")
	if !errors.Is(err, identity.ErrLogoutInvalid) || s.lastEntry().Details["reason"] != "invalid" {
		t.Fatalf("a forged token: %v, %+v", err, s.lastEntry())
	}
}

// One address flooding a provider's logout with forged tokens is limited
// on its own and spends nothing of the provider's budget; the provider's
// own token still gets through. A replay spends nothing either, and a
// token refused by the spent budget is audited and may come again.
func TestForgedAndReplayedLogoutsDoNotShutOutTheProvider(t *testing.T) {
	perAddress, perProvider := identitytest.NewBudget(30), identitytest.NewBudget(2)
	s := newSignOnHarness(t, signon.WithLogoutLimits(perAddress, perProvider))
	attacker := identitytest.From("203.0.113.9")
	for i := range 40 {
		want := identity.ErrLogoutInvalid
		if i >= 30 {
			want = identity.ErrRateLimited
		}
		if err := s.signOns.LogoutByProvider(attacker, s.provider.ID, "forged"); !errors.Is(err, want) {
			t.Fatalf("forged token %d: %v, want %v", i, err, want)
		}
	}
	if perProvider.Spent() != 0 {
		t.Fatalf("forged tokens spent %d of the provider's budget", perProvider.Spent())
	}
	provider := identitytest.From("198.51.100.7")
	if err := s.signOns.LogoutByProvider(provider, s.provider.ID, "logout:sub-1:"); err != nil {
		t.Fatalf("the provider's token after the flood: %v", err)
	}
	if err := s.signOns.LogoutByProvider(provider, s.provider.ID, "logout:sub-1:"); !errors.Is(err, identity.ErrLogoutReplayed) || perProvider.Spent() != 1 {
		t.Fatalf("a replay: %v, budget spent %d", err, perProvider.Spent())
	}
	if err := s.signOns.LogoutByProvider(provider, s.provider.ID, "logout:sub-2:"); err != nil {
		t.Fatal(err)
	}
	if err := s.signOns.LogoutByProvider(provider, s.provider.ID, "logout:sub-3:"); !errors.Is(err, identity.ErrRateLimited) {
		t.Fatalf("over the provider's budget: %v", err)
	}
	if e := s.lastEntry(); e.Outcome != audit.OutcomeFailure || e.Details["reason"] != "rate_limited" {
		t.Fatalf("a verified token over the budget was audited as %+v", e)
	}
	perProvider.Reset() // the window passes
	if err := s.signOns.LogoutByProvider(provider, s.provider.ID, "logout:sub-3:"); err != nil {
		t.Fatalf("a token refused by the budget, again: %v", err)
	}
}

func TestALogoutNeedsAProviderAndHasItsURL(t *testing.T) {
	s := newSignOnHarness(t)
	if err := s.signOns.LogoutByProvider(context.Background(), uuid.New(), "logout:a:b"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("an unknown provider: %v", err)
	}
	if got := s.signOns.SignOnLogoutURL(s.provider.ID); got != "https://chat.example/api/v1/sign-on/providers/"+s.provider.ID.String()+"/logout" {
		t.Fatalf("logout URL %s", got)
	}
}

// linkBob links bob to the flow's person, sub-1, from his passkey session.
func (s *signOnHarness) linkBob() identity.SignedIn {
	s.T.Helper()
	bob := s.Member()
	if _, err := s.signOns.StartSignOnLink(s.As(bob.Token), nil, s.provider.ID); err != nil {
		s.T.Fatal(err)
	}
	if _, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox"); err != nil {
		s.T.Fatal(err)
	}
	return bob
}

func TestRemovingALinkEndsTheSessionsItStarted(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.linkBob()
	session := s.ssoSession("idp-1", signon.SignOnStart{})
	bobCtx := s.As(bob.Token)
	links, err := s.signOns.SignOnLinks(bobCtx)
	if err != nil || len(links) != 1 {
		t.Fatalf("links %+v, %v", links, err)
	}
	if err := s.signOns.Unlink(bobCtx, links[0].ID); err != nil {
		t.Fatal(err)
	}
	if s.live(session) || !s.live(bob.Token) {
		t.Fatalf("after unlinking: the link's session %v, the passkey's %v", s.live(session), s.live(bob.Token))
	}
	if e := s.lastEntry(); e.Action != audit.SignOnUnlinked || e.Details["sessions"] == "" {
		t.Fatalf("the unlink was audited as %+v", e)
	}
	if len(*s.ended) != 1 || (*s.ended)[0] != bob.User.ID {
		t.Fatalf("realtime was told of %v, want bob", *s.ended)
	}
}

// Two providers may share an issuer (another client at the same identity
// provider); a link is the provider's it was made through, which alone
// signs in with it, and each one's logout ends only the sessions it
// started, whatever subject it names.
func TestALogoutEndsOnlyItsOwnProvidersSessions(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.linkBob()
	viaFirst := s.ssoSession("idp-1", signon.SignOnStart{})
	second, err := s.signOns.CreateSignOnProvider(s.admin, signon.SignOnProviderChange{
		Name: new("Second client"), Issuer: new(issuer), ClientID: new("aiyori-2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.signOns.StartSignOn(context.Background(), nil, second.ID, signon.SignOnStart{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox"); !errors.Is(err, identity.ErrSignOnUnknown) {
		t.Fatalf("the first provider's link signed in through the second: %v", err)
	}
	s.flow.Person.Subject = "sub-2"
	if _, err := s.signOns.StartSignOnLink(s.As(bob.Token), nil, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.signOns.StartSignOn(context.Background(), nil, second.ID, signon.SignOnStart{}); err != nil {
		t.Fatal(err)
	}
	out, err := s.signOns.FinishSignOn(context.Background(), nil, "Firefox")
	if err != nil || out.SignedIn == nil {
		t.Fatalf("sign-in through the second provider: %+v, %v", out, err)
	}
	viaSecond := out.SignedIn.Token
	for _, token := range []string{"logout:sub-2:", "logout:sub-1:"} {
		if err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, token); err != nil {
			t.Fatal(err)
		}
	}
	if s.live(viaFirst) || !s.live(viaSecond) {
		t.Fatalf("first %v, second %v: the first provider's logout reached the second's session", s.live(viaFirst), s.live(viaSecond))
	}
}

func TestEndingASessionTellsRealtimeAndItStaysEnded(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.Member()
	ctx := s.As(bob.Token)
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Service.Admit(context.Background(), p.UserID, uuid.UUID{}, p.SessionID); err != nil {
		t.Fatalf("a live session: %v", err)
	}
	if err := sessions.New(s.Service, s.Store).RevokeSession(ctx, p.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Service.Admit(context.Background(), p.UserID, uuid.UUID{}, p.SessionID); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("a revoked session: %v", err)
	}
	if _, err := s.Service.Admit(context.Background(), p.UserID, uuid.UUID{}, uuid.New()); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("an unknown session: %v", err)
	}
	if err := sessions.New(s.Service, s.Store).Logout(s.As(s.Member().Token)); err != nil {
		t.Fatal(err)
	}
	if err := sessions.New(s.Service, s.Store).RevokeAllSessions(ctx); err != nil {
		t.Fatal(err)
	}
	if len(*s.ended) != 3 || (*s.ended)[0] != bob.User.ID || (*s.ended)[2] != bob.User.ID {
		t.Fatalf("realtime was told of %v", *s.ended)
	}
}

func TestRemovingAProviderEndsTheSessionsItStarted(t *testing.T) {
	s := newSignOnHarness(t)
	bob := s.linkBob()
	session := s.ssoSession("idp-1", signon.SignOnStart{})
	if err := s.signOns.DeleteSignOnProvider(s.admin, s.provider.ID); err != nil {
		t.Fatal(err)
	}
	if s.live(session) || !s.live(bob.Token) {
		t.Fatalf("after removing the provider: its session %v, the passkey's %v", s.live(session), s.live(bob.Token))
	}
	if e := s.lastEntry(); e.Action != audit.SignOnProviderDeleted || e.Details["sessions"] == "" || e.Details["links"] != "1" {
		t.Fatalf("the removal was audited as %+v", e)
	}
	if len(*s.ended) != 1 || (*s.ended)[0] != bob.User.ID {
		t.Fatalf("realtime was told of %v, want bob", *s.ended)
	}
	// The link goes with its provider: one added again is another one.
	if links, err := s.signOns.SignOnLinks(s.As(bob.Token)); err != nil || len(links) != 0 {
		t.Fatalf("the link stayed after its provider: %+v, %v", links, err)
	}
}

// A provider session of any length is kept, as its hash, and ends by it.
func TestALongProviderSessionEndsByItsSID(t *testing.T) {
	s := newSignOnHarness(t)
	s.linkBob()
	long := strings.Repeat("s", 1000)
	session := s.ssoSession(long, signon.SignOnStart{})
	other := s.ssoSession(long+"x", signon.SignOnStart{})
	if err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "logout::"+long); err != nil {
		t.Fatal(err)
	}
	if s.live(session) || !s.live(other) {
		t.Fatalf("by a long sid: its session %v, another %v", s.live(session), s.live(other))
	}
	if got := identity.SIDHash("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" || identity.SIDHash("") != "" {
		t.Fatalf("SIDHash = %s", got)
	}
}

// A provider that ends many sessions at once sends its tokens from one
// address: with the address limit at least the provider's budget, the
// whole burst gets through.
func TestAProvidersMassLogoutFromOneAddressGetsThrough(t *testing.T) {
	const burst = 120
	s := newSignOnHarness(t, signon.WithLogoutLimits(identitytest.NewBudget(burst), identitytest.NewBudget(burst)))
	provider := identitytest.From("198.51.100.7")
	for i := range burst {
		if err := s.signOns.LogoutByProvider(provider, s.provider.ID, "logout:sub-"+strconv.Itoa(i)+":"); err != nil {
			t.Fatalf("token %d of the burst: %v", i, err)
		}
	}
}

// A token signed with a key not yet fetched, moments after a fetch, is
// for the provider to send again: neither audited nor spending its budget.
func TestALogoutWithAnUnfetchedKeyIsForTheProviderToRetry(t *testing.T) {
	perProvider := identitytest.NewBudget(2)
	s := newSignOnHarness(t, signon.WithLogoutLimits(identitytest.NewBudget(30), perProvider))
	entries := len(s.log.Entries())
	err := s.signOns.LogoutByProvider(identitytest.From("198.51.100.7"), s.provider.ID, "rotated:sub-1:")
	busy, ok := errors.AsType[*identity.LogoutKeysBusyError](err)
	if !ok || busy.RetryAfter != signontest.RotatedRetryAfter {
		t.Fatalf("a token with an unfetched key: %v", err)
	}
	if perProvider.Spent() != 0 || len(s.log.Entries()) != entries {
		t.Fatalf("it spent %d of the budget and wrote %d entries", perProvider.Spent(), len(s.log.Entries())-entries)
	}
}

// A logout answered 503 because the provider's keys could not be fetched
// is warned of with why, once per provider and window however many come,
// so an operator tells a broken key set URL from a key rotation; one
// answered 503 moments after a fetch, as forged tokens are, is not, nor
// one whose own request ended, as while it waited for another fetch. The
// cause is logged redacted, and no token content.
func TestALogoutWhoseKeysCouldNotBeFetchedIsWarnedOfOnce(t *testing.T) {
	var logged bytes.Buffer
	s := newSignOnHarness(t, signon.WithLogger(slog.New(slog.NewTextHandler(&logged, nil)), identitytest.NewBudget(1)))
	err := s.signOns.LogoutByProvider(identitytest.From("198.51.100.7"), s.provider.ID, "rotated:sub-1:")
	if _, ok := errors.AsType[*identity.LogoutKeysBusyError](err); !ok || logged.Len() != 0 {
		t.Fatalf("a token moments after a fetch: %v, logged %q", err, logged.String())
	}
	ended, cancel := context.WithCancel(identitytest.From("198.51.100.7"))
	cancel()
	err = s.signOns.LogoutByProvider(ended, s.provider.ID, "unfetched:sub-1:")
	if _, ok := errors.AsType[*identity.LogoutKeysBusyError](err); !ok || logged.Len() != 0 {
		t.Fatalf("a request that ended: %v, logged %q", err, logged.String())
	}
	for _, token := range []string{"unfetched:sub-1:", "unfetched:sub-2:"} {
		err = s.signOns.LogoutByProvider(identitytest.From("198.51.100.7"), s.provider.ID, token)
		if _, ok := errors.AsType[*identity.LogoutKeysBusyError](err); !ok {
			t.Fatalf("%s, whose keys could not be fetched: %v", token, err)
		}
	}
	log := logged.String()
	if n := strings.Count(log, "level=WARN"); n != 1 {
		t.Fatalf("%d warnings for two tokens: %q", n, log)
	}
	wants := []string{"provider=" + s.provider.ID.String(), "retry_after=42s", `error_message="fetch the key set: status 404"`}
	for _, want := range wants {
		if !strings.Contains(log, want) {
			t.Errorf("the log %q lacks %s", log, want)
		}
	}
	if strings.Contains(log, "sub-1") || strings.Contains(log, "s3cret") || strings.Contains(log, signontest.UnfetchedCauseText) {
		t.Errorf("the log %q holds the token or the cause's text", log)
	}
}

// Should ending the sessions fail, the token is not used up: the
// provider's retry of the same token ends them instead of being refused as
// a replay while the sessions live on.
func TestALogoutThatFailedToEndTheSessionsMayComeAgain(t *testing.T) {
	s := newSignOnHarness(t)
	s.linkBob()
	laptop := s.ssoSession("idp-1", signon.SignOnStart{})
	down := errors.New("database unavailable")
	s.Store.FailEndSignOnSessions(down)
	if err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "logout:sub-1:idp-1"); !errors.Is(err, down) || !s.live(laptop) {
		t.Fatalf("a logout the database failed: %v, session live %v", err, s.live(laptop))
	}
	if err := s.signOns.LogoutByProvider(context.Background(), s.provider.ID, "logout:sub-1:idp-1"); err != nil || s.live(laptop) {
		t.Fatalf("the provider's retry: %v, session live %v", err, s.live(laptop))
	}
	if e := s.lastEntry(); e.Outcome != "" || e.Details["count"] != "1" {
		t.Fatalf("the retry was audited as %+v", e)
	}
}

// A key set that times out is warned of, though its cause is a deadline
// like that of a request that ended.
func TestALogoutWhoseKeySetTimesOutIsWarnedOf(t *testing.T) {
	var logged bytes.Buffer
	s := newSignOnHarness(t, signon.WithLogger(slog.New(slog.NewTextHandler(&logged, nil)), identitytest.NewBudget(1)))
	err := s.signOns.LogoutByProvider(identitytest.From("198.51.100.7"), s.provider.ID, "timedout:sub-1:")
	if _, ok := errors.AsType[*identity.LogoutKeysBusyError](err); !ok {
		t.Fatalf("a token whose key set timed out: %v", err)
	}
	if log := logged.String(); strings.Count(log, "level=WARN") != 1 || !strings.Contains(log, `error_message="fetch the key set: timeout"`) {
		t.Fatalf("the log %q does not warn of the timeout", log)
	}
}
