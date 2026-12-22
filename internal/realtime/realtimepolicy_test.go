// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	"github.com/bds421/rho-kit/security/v2/jwtutil"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/realtime/realtimetest"
)

// testTokens signs and verifies connection tokens as serve does.
func testTokens(t *testing.T) (Tokens, func(identity.Principal) jwtutil.Claims) {
	t.Helper()
	keys, err := kitcentrifuge.NewConnectionTokens(t.Context(), kitcentrifuge.TokenConfig{
		SigningKeyPEM: realtimetest.SigningKey(t), Issuer: realtimeIssuer, Audience: realtimeAudience, Lifetime: Lifetime,
		StringClaims: []string{ChannelsClaim, keyClaim, sessionClaim},
	})
	if err != nil {
		t.Fatal(err)
	}
	tokens := Tokens{signer: keys.Signer, Now: time.Now, lifetime: Lifetime}
	return tokens, func(p identity.Principal) jwtutil.Claims {
		t.Helper()
		token, _, err := tokens.Issue(t.Context(), p)
		if err != nil {
			t.Fatal(err)
		}
		claims, err := keys.Verifier.VerifyContext(t.Context(), token, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return *claims
	}
}

// allowAll is a rule whose account, key and conversations all pass.
func allowAll() readers {
	return readers{
		active:   func(context.Context, []uuid.UUID) error { return nil },
		admit:    admitting(),
		readable: func(context.Context, uuid.UUID, uuid.UUID) error { return nil },
		guests:   func(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil },
	}
}

func TestAKeyLimitedToChannelsSubscribesOnlyThere(t *testing.T) {
	t.Parallel()
	_, claimsOf := testTokens(t)
	me, allowed, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	key := identity.Principal{UserID: me, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{allowed}}
	rule := allowAll() // the account reads everything
	reply, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(key))
	if err != nil {
		t.Fatal(err)
	}
	// A key's connection keeps nobody online (connectionOf); a key limited
	// to channels is refused its user topic, and the states of whom it
	// watches come within its channels only (withinReach).
	if !keyConnection(reply.Context) {
		t.Error("a key's connection would count for presence")
	}
	for channel, allowedHere := range map[string]bool{
		chat.ChannelTopic(allowed): true, chat.ChannelTopic(other): false, chat.UserTopic(me): false, chat.PublicChannels: false,
		identity.DirectoryTopic: true,
	} {
		err := rule.subscribeRule(reply.Context, kitcentrifuge.ChannelAuthEvent{UserID: me.String(), Channel: channel})
		if (err == nil) != allowedHere {
			t.Errorf("%s: allowed = %v, want %v", channel, err == nil, allowedHere)
		}
	}
}

// A key's token names the key and a browser's token its session: once the
// key is revoked or the session ended (signed out, revoked, ended by the
// provider or with its link), that connection is refused when it
// reconnects, while the account's others connect. A disabled account does
// not connect.
func TestARevokedKeysOrEndedSessionsConnectionDoesNotComeBack(t *testing.T) {
	t.Parallel()
	_, claimsOf := testTokens(t)
	revoked, disabled, ended := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	rule := refusing(revoked, disabled)
	rule.admit = admitting(revoked, disabled, ended)
	for name, c := range map[string]struct {
		p    identity.Principal
		want bool
	}{
		"session":          {identity.Principal{UserID: uuid.NewV7(), SessionID: uuid.NewV7()}, true},
		"live key":         {identity.Principal{UserID: uuid.NewV7(), KeyID: uuid.NewV7()}, true},
		"revoked key":      {identity.Principal{UserID: uuid.NewV7(), KeyID: revoked}, false},
		"disabled account": {identity.Principal{UserID: disabled, SessionID: uuid.NewV7()}, false},
		"ended session":    {identity.Principal{UserID: uuid.NewV7(), SessionID: ended}, false},
	} {
		if _, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(c.p)); (err == nil) != c.want {
			t.Errorf("%s: connects = %v, want %v", name, err == nil, c.want)
		}
	}
}

// admitting is an admission that refuses the accounts, keys and sessions
// it names, and finds no guest.
func admitting(refused ...uuid.UUID) func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error) {
	return func(_ context.Context, user, key, session uuid.UUID) (bool, error) {
		for _, id := range []uuid.UUID{user, key, session} {
			if id != (uuid.UUID{}) && slices.Contains(refused, id) {
				return false, identity.ErrUnauthenticated
			}
		}
		return false, nil
	}
}

// refusing is a rule that refuses one key and one account.
func refusing(key, account uuid.UUID) readers {
	rule := allowAll()
	rule.admit = admitting(key, account)
	rule.active = func(_ context.Context, ids []uuid.UUID) error {
		if slices.Contains(ids, account) {
			return identity.ErrUnauthenticated
		}
		return nil
	}
	return rule
}

// pastItsEnd is a rule whose account is still enabled but signs in no
// more: a guest past its end before the sweep (docs/explanation/guests.md).
func pastItsEnd(account uuid.UUID) readers {
	rule := allowAll()
	rule.admit = admitting(account)
	return rule
}

// A refresh passes the connect rules again and keeps the connection's
// binding: the same key, the same channels, no key where there was none.
func TestARefreshKeepsTheConnectionsBinding(t *testing.T) {
	t.Parallel()
	_, claimsOf := testTokens(t)
	me, key, a, b := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	session := identity.Principal{UserID: me, SessionID: uuid.NewV7()}
	limited := identity.Principal{UserID: me, KeyID: key, Channels: []uuid.UUID{a, b}}
	for name, c := range map[string]struct {
		connected, refreshed identity.Principal
		rule                 readers
		want                 bool
	}{
		"session":                {session, session, allowAll(), true},
		"limited key":            {limited, identity.Principal{UserID: me, KeyID: key, Channels: []uuid.UUID{b, a}}, allowAll(), true},
		"session becomes a key":  {session, identity.Principal{UserID: me, KeyID: key}, allowAll(), false},
		"key becomes a session":  {limited, session, allowAll(), false},
		"another key":            {limited, identity.Principal{UserID: me, KeyID: uuid.NewV7(), Channels: []uuid.UUID{a, b}}, allowAll(), false},
		"key widens its reach":   {limited, identity.Principal{UserID: me, KeyID: key}, allowAll(), false},
		"key changes channels":   {limited, identity.Principal{UserID: me, KeyID: key, Channels: []uuid.UUID{a}}, allowAll(), false},
		"key revoked since":      {limited, limited, refusing(key, uuid.UUID{}), false},
		"account disabled since": {session, session, refusing(uuid.UUID{}, me), false},
		"session ended since":    {session, session, readers{active: allowAll().active, admit: admitting(session.SessionID)}, false},
		"guest past its end":     {session, session, pastItsEnd(me), false},
		"another session":        {session, identity.Principal{UserID: me, SessionID: uuid.NewV7()}, allowAll(), false},
	} {
		connected, err := allowAll().connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(c.connected))
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.rule.refreshPolicy(connected.Context, kitcentrifuge.Connection{}, gocentrifuge.RefreshEvent{}, claimsOf(c.refreshed))
		if (err == nil) != c.want {
			t.Errorf("%s: refreshed = %v, want %v", name, err == nil, c.want)
		}
	}
}

// exp counts in whole seconds, so issue rounds the expiry up: a token
// lasts its lifetime at least, a second more at most.
func TestATokenLastsItsLifetimeAtLeast(t *testing.T) {
	t.Parallel()
	tokens, _ := testTokens(t)
	tokens.lifetime = time.Second
	start := time.Unix(1_800_000_000, 0)
	for issued, want := range map[time.Duration]time.Time{
		0:                      start.Add(time.Second),
		900 * time.Millisecond: start.Add(2 * time.Second),
	} {
		tokens.Now = func() time.Time { return start.Add(issued) }
		if _, expires, err := tokens.Issue(t.Context(), identity.Principal{UserID: uuid.NewV7()}); err != nil || !expires.Equal(want) {
			t.Errorf("issued at +%v: expires %v, %v; want %v", issued, expires, err, want)
		}
	}
}

// A token lasts no longer than what the caller signed in with, so the
// connection of a guest whose access ends, or of an expiring session or
// key, ends then: its refresh is refused.
func TestATokenEndsWithTheCredential(t *testing.T) {
	t.Parallel()
	tokens, _ := testTokens(t)
	start := time.Unix(1_800_000_000, 0)
	tokens.Now = func() time.Time { return start }
	for until, want := range map[time.Time]time.Time{
		{}:                              start.Add(Lifetime),
		start.Add(Lifetime + time.Hour): start.Add(Lifetime),
		start.Add(90*time.Second + 500*time.Millisecond): start.Add(90 * time.Second),
	} {
		if _, expires, err := tokens.Issue(t.Context(), identity.Principal{UserID: uuid.NewV7(), Until: until}); err != nil || !expires.Equal(want) {
			t.Errorf("until %v: expires %v, %v; want %v", until, expires, err, want)
		}
	}
}

// Connecting asks identity once (the credential, and whether the account
// is a guest) and chat once (its head topics), the two side by side: each
// read here waits for the other to start, so a connect that read them in
// turn would never finish. Subscribing to the workspace's topics then
// asks identity no more whether the account is a guest.
// sideBySide is how long one read of connecting waits for the other; a
// connect that reads them one after the other fails after it instead of
// hanging. Only a hang reaches it, however busy the machine.
const sideBySide = time.Minute

// meet waits for the other read to have begun, at most sideBySide.
func meet(other <-chan struct{}, apart *atomic.Int32) error {
	select {
	case <-other:
		return nil
	case <-time.After(sideBySide):
		apart.Add(1)
		return errors.New("the other read did not begin")
	}
}

func TestConnectingReadsIdentityAndChatOnceSideBySide(t *testing.T) {
	t.Parallel()
	_, claimsOf := testTokens(t)
	for name, guest := range map[string]bool{"member": false, "guest": true} {
		var admissions, headReads, guestReads, apart atomic.Int32
		admitting, reading := make(chan struct{}), make(chan struct{})
		rule := allowAll()
		rule.admit = func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error) {
			admissions.Add(1)
			close(admitting)
			return guest, meet(reading, &apart)
		}
		rule.heads = func(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
			headReads.Add(1)
			close(reading)
			return nil, meet(admitting, &apart)
		}
		rule.guests = func(context.Context, []uuid.UUID) ([]uuid.UUID, error) {
			guestReads.Add(1)
			return nil, nil
		}
		me := uuid.NewV7()
		reply, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(identity.Principal{UserID: me, SessionID: uuid.NewV7()}))
		if err != nil || apart.Load() != 0 {
			t.Fatalf("%s: connect: %v; the two reads did not run side by side", name, err)
		}
		for _, topic := range []string{chat.PublicChannels, identity.DirectoryTopic} {
			err := rule.subscribeRule(reply.Context, kitcentrifuge.ChannelAuthEvent{UserID: me.String(), Channel: topic})
			if (err == nil) == guest {
				t.Errorf("%s on %s: allowed = %v", name, topic, err == nil)
			}
		}
		if admissions.Load() != 1 || headReads.Load() != 1 || guestReads.Load() != 0 {
			t.Errorf("%s: %d admissions, %d head reads, %d guest reads; want 1, 1, 0", name, admissions.Load(), headReads.Load(), guestReads.Load())
		}
	}
}
