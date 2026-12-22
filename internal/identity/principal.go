// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/security/v2/apikey"
)

// Principal is the verified caller of a request: a person in a browser
// session, or an account through one of its API keys.
type Principal struct {
	UserID uuid.UUID
	Role   Role
	// SessionID is set for a browser session.
	SessionID uuid.UUID
	// KeyID and Scopes are set for an API key; the key may do only what
	// its scopes allow, on top of what its owner's role allows.
	KeyID  uuid.UUID
	Scopes []string
	// Channels is set for a key limited to channels (ADR 0009): it reaches
	// only those, on top of what its owner may read.
	Channels []uuid.UUID
	// Client is the OAuth client of a grant (docs/explanation/mcp-oauth.md), set with KeyID:
	// its token works only at the MCP endpoint (MCPPath).
	Client string
	// Reading is set for a grant while its owner lets it read with their
	// memberships (docs/explanation/mcp-oauth.md); the scopes middleware runs its read
	// operations as the owner (AsOwner).
	Reading *OwnerReading
	// ReadsFor is the connected tool's account a principal of AsOwner reads
	// for, and Handle the owner access it reads under; zero otherwise.
	ReadsFor uuid.UUID
	Handle   uuid.UUID
	// Invocation is the read handle of an external agent's invocation the
	// call presents (InvocationHeader, ADR 0040), with an API key or an
	// OAuth grant only; the invocations module checks it where the agent
	// reads as no member. Empty otherwise.
	Invocation string
	// Until is when what the caller signed in with stops working, the
	// first of its session's or key's expiry and a guest's end of access;
	// a realtime token lasts no longer. Zero for work rebuilt later
	// (PrincipalOf).
	Until time.Time
	// SignedInAt is when the person proved who they are for the browser
	// session (identity.Session.AuthenticatedAt); zero for a key and for a
	// sign-on that used the provider's own session (RequireFreshSession).
	SignedInAt time.Time
	// operation is the ordinary scope of what a key does now (ForOperation),
	// whose area and level its admin rights are checked against.
	operation string
}

// Guest reports whether the caller is a guest (docs/explanation/guests.md): it reads no
// public channel, sees only the people it shares a channel with and
// reaches only the operations open to guests.
func (p Principal) Guest() bool { return p.Role == RoleGuest }

// ReadsPublic reports whether the caller reads public channels it is no
// member of: everyone signed in but a guest (docs/explanation/guests.md), except a call
// that presents an invocation's read handle, which reads only within the
// invocation's grant, in public channels too (ADR 0040). The agent's own
// key without the handle reads them as before.
func (p Principal) ReadsPublic() bool { return !p.Guest() && p.Invocation == "" }

// ViaKey reports whether the caller authenticated with an API key.
func (p Principal) ViaKey() bool { return p.KeyID != uuid.UUID{} }

// Allows reports whether the caller may use scope: a session may use
// every scope, a key only its own.
func (p Principal) Allows(scope string) bool { return !p.ViaKey() || slices.Contains(p.Scopes, scope) }

// Limited reports whether the caller is a key limited to channels.
func (p Principal) Limited() bool { return p.Channels != nil }

// Reaches reports whether the caller's credential reaches a channel: a
// session and an unlimited key reach every one, a limited key only its
// own. Whether the owner may read the channel is the asking module's
// check; this one comes on top of it.
func (p Principal) Reaches(channelID uuid.UUID) bool {
	return p.Channels == nil || slices.Contains(p.Channels, channelID)
}

type principalKey struct{}

// WithPrincipal returns ctx carrying p. The authentication middleware
// calls it with what [Service.Authenticate] or [Service.AuthenticateKey]
// returned, and work that runs later on someone's behalf (the scheduled
// messages' round) with what [Service.PrincipalOf] returned, never with a principal built
// by hand.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the caller, or ErrUnauthenticated.
func PrincipalFrom(ctx context.Context) (Principal, error) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	if !ok {
		return Principal{}, ErrUnauthenticated
	}
	return p, nil
}

// ForOperation returns the caller doing what needs scope, an ordinary
// "<tag>:read" or "<tag>:write": its area and level. A key acts as admin
// only with that area's admin scope at that level (AdminScope), so an
// admin's key with admin rights in one area has none in another (ADR
// 0009). The API's scopes middleware calls it for every operation, which
// is how MCP's, A2A's and AG-UI's calls get theirs too; work that runs
// later on a key's behalf (a scheduled message, a connector's import)
// calls it with the scope of what it does. A key without one has no admin
// rights.
func (p Principal) ForOperation(scope string) Principal {
	p.operation = scope
	return p
}

// Doing is ForOperation for work done later on the caller's behalf, step
// by step as an operation would be: a key without scope is refused
// (ErrForbidden), so the work never does more than the key that asked
// for it; a browser session's caller passes, as before (ADR 0009).
func (p Principal) Doing(scope string) (Principal, error) {
	if !p.Allows(scope) {
		return Principal{}, fmt.Errorf("%w: the API key that asked for this has no %s", ErrForbidden, scope)
	}
	return p.ForOperation(scope), nil
}

// ActsAsAdmin reports whether the caller may use admin rights across the
// workspace: an admin account; for an API key also the admin scope of the
// area and level it acts in (ForOperation); never a key limited to
// channels, which acts workspace-wide in nothing (ADR 0009). Every module
// checks workspace-wide admin rights with it, so a narrow key of an admin
// stays narrow.
func (p Principal) ActsAsAdmin() bool { return p.adminRights() && !p.Limited() }

// ActsAsAdminIn reports whether the caller may use admin rights in one
// channel: those of ActsAsAdmin, or those of a limited key in a channel it
// reaches.
func (p Principal) ActsAsAdminIn(channelID uuid.UUID) bool {
	return p.adminRights() && p.Reaches(channelID)
}

func (p Principal) adminRights() bool {
	switch {
	case p.Role != RoleAdmin:
		return false
	case !p.ViaKey():
		return true
	}
	return p.operation != "" && slices.Contains(p.Scopes, AdminScope(p.operation))
}

func requireAdmin(ctx context.Context) (Principal, error) {
	p, err := PrincipalFrom(ctx)
	if err != nil {
		return Principal{}, err
	}
	if !p.ActsAsAdmin() {
		return Principal{}, ErrForbidden
	}
	return p, nil
}

// requireSession refuses API keys: what it guards (keys, sessions) must
// not be reachable with a leaked key, or the key would outlive its revocation.
func requireSession(ctx context.Context) (Principal, error) {
	p, err := PrincipalFrom(ctx)
	if err != nil {
		return Principal{}, err
	}
	if p.ViaKey() {
		return Principal{}, ErrForbidden
	}
	return p, nil
}

// requireAdminSession is requireAdmin from a browser session.
func (s *Service) requireAdminSession(ctx context.Context) (Principal, error) {
	if _, err := requireSession(ctx); err != nil {
		return Principal{}, err
	}
	return requireAdmin(ctx)
}

// Authenticate returns the caller a session token belongs to. It reads the
// person's current role, so a role change applies to the next request.
func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	sum := apikey.Hash(token)
	session, err := s.store.SessionByTokenHash(ctx, sum[:])
	if errors.Is(err, ErrNotFound) {
		return Principal{}, ErrUnauthenticated
	}
	if err != nil {
		return Principal{}, fmt.Errorf("look up session: %w", err)
	}
	now := s.now()
	if !s.live(session, now) {
		return Principal{}, ErrUnauthenticated
	}
	user, err := s.store.UserByID(ctx, session.UserID)
	if err != nil {
		return Principal{}, fmt.Errorf("look up account: %w", err)
	}
	end, ok, err := s.usable(ctx, user, now)
	if err != nil || !ok {
		return Principal{}, cmp.Or(err, ErrUnauthenticated)
	}
	if now.Sub(session.LastSeenAt) >= s.settings.TouchInterval {
		if err := s.store.TouchSession(ctx, session.ID, now); err != nil {
			return Principal{}, fmt.Errorf("record session use: %w", err)
		}
	}
	p := Principal{UserID: user.ID, Role: user.Role, SessionID: session.ID, Until: earliest(session.ExpiresAt, end)}
	if session.AuthenticatedAt != nil {
		p.SignedInAt = *session.AuthenticatedAt
	}
	return p, nil
}

// usable reports whether an account still signs in at now: enabled and,
// for a guest (docs/explanation/guests.md), before the end of its access, which it returns
// (zero for everyone else). The sweep disables a guest once a round; this
// holds the end to the minute.
func (s *Service) usable(ctx context.Context, u User, now time.Time) (time.Time, bool, error) {
	if u.Disabled || u.Role != RoleGuest {
		return time.Time{}, signsIn(u, nil, now), nil
	}
	terms, err := s.store.GuestsOf(ctx, []uuid.UUID{u.ID})
	if err != nil {
		return time.Time{}, false, fmt.Errorf("look up guest: %w", err)
	}
	if len(terms) != 1 {
		return time.Time{}, false, nil
	}
	return terms[0].ExpiresAt, signsIn(u, &terms[0].ExpiresAt, now), nil
}

// earliest is the first of a credential's expiry and an end of access,
// which is zero when there is none.
func earliest(expires, end time.Time) time.Time {
	if !end.IsZero() && end.Before(expires) {
		return end
	}
	return expires
}

// live reports whether a session still signs in at now: not revoked,
// expired or idle too long.
func (s *Service) live(session Session, now time.Time) bool {
	return !session.Revoked && now.Before(session.ExpiresAt) && now.Sub(session.LastSeenAt) < s.settings.IdleTimeout
}

// AuthenticateKey returns the caller a token belongs to. Every failure is
// ErrUnauthenticated, so the answer tells nothing about which keys exist.
func (s *Service) AuthenticateKey(ctx context.Context, token string) (Principal, error) {
	rawID, secret, err := parseKey(token)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	id, err := uuid.Parse(rawID)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	key, err := s.store.APIKeyByID(ctx, id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Principal{}, fmt.Errorf("look up key: %w", err)
	}
	// An unknown id is checked against an empty record, so it costs the
	// same hash and compare as a known one.
	now := s.now()
	if verify(key, secret, now) != nil || errors.Is(err, ErrNotFound) || key.ClientID != nil {
		return Principal{}, ErrUnauthenticated
	}
	owner, err := s.store.UserByID(ctx, key.UserID)
	if err != nil {
		return Principal{}, fmt.Errorf("look up key owner: %w", err)
	}
	end, ok, err := s.usable(ctx, owner, now)
	if err != nil || !ok {
		return Principal{}, cmp.Or(err, ErrUnauthenticated)
	}
	if err := s.keyHolder(ctx, owner); err != nil {
		return Principal{}, err
	}
	if key.LastUsedAt == nil || now.Sub(*key.LastUsedAt) >= s.settings.TouchInterval {
		if err := s.store.TouchAPIKey(ctx, key.ID, now); err != nil {
			return Principal{}, fmt.Errorf("record key use: %w", err)
		}
	}
	p := keyPrincipal(owner, key)
	p.Until = earliest(key.ExpiresAt, end)
	return p, nil
}

// parseKey splits a token into its id and secret, under APIKeyPrefix or
// legacyAPIKeyPrefix; any other prefix is malformed.
func parseKey(token string) (id, secret string, err error) {
	for _, prefix := range []string{APIKeyPrefix, legacyAPIKeyPrefix} {
		if id, secret, err = apikey.Parse(token, prefix); err == nil {
			return id, secret, nil
		}
	}
	return "", "", err
}

// keyPrincipal is what a key may do: its owner's role, narrowed to its
// scopes and, for a key limited to some channels, to those. Both
// AuthenticateKey and PrincipalOf build it here, so whatever narrows a key
// holds for a request and for work done later on its behalf alike.
func keyPrincipal(owner User, key APIKey) Principal {
	p := Principal{UserID: owner.ID, Role: owner.Role, KeyID: key.ID, Scopes: key.Scopes, Channels: key.Channels}
	if key.ClientID != nil {
		p.Client = *key.ClientID
	}
	return p
}

// PrincipalOf rebuilds the caller who asked for work that runs later (a
// scheduled message), as they would authenticate now: ErrNotFound when
// the account is disabled or gone, ErrUnauthenticated when keyID is set
// and that key of the account is revoked, expired or gone. With keyID the
// zero UUID it is the account as in a browser session, without one. It
// checks no caller.
func (s *Service) PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (Principal, error) {
	owner, err := s.store.UserByID(ctx, userID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Principal{}, fmt.Errorf("look up account: %w", err)
	}
	_, ok, err := s.usable(ctx, owner, s.now())
	switch {
	case err != nil:
		return Principal{}, err
	case !ok || owner.ID != userID:
		return Principal{}, ErrNotFound
	case keyID == (uuid.UUID{}):
		return Principal{UserID: owner.ID, Role: owner.Role}, nil
	}
	if err := s.keyHolder(ctx, owner); err != nil {
		return Principal{}, err
	}
	key, err := s.store.APIKeyLimits(ctx, keyID)
	switch {
	case errors.Is(err, ErrNotFound):
		return Principal{}, ErrUnauthenticated
	case err != nil:
		return Principal{}, fmt.Errorf("look up key: %w", err)
	case key.UserID != owner.ID || key.Revoked || !s.now().Before(key.ExpiresAt):
		return Principal{}, ErrUnauthenticated
	}
	return keyPrincipal(owner, key), nil
}

// Refused reports whether err is a refusal of PrincipalOf or Doing (the
// account or key may no longer act) and no failure that may pass, such as
// a lost connection: work that runs later gives up only on a refusal.
func Refused(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrUnauthenticated)
}

func verify(key APIKey, secret string, now time.Time) error {
	record := apikey.Key{ExpiresAt: key.ExpiresAt}
	copy(record.Hash[:], key.SecretHash)
	if key.Revoked {
		record.RevokedAt = now
	}
	if record.ExpiresAt.IsZero() { // an empty record never verifies
		record.ExpiresAt = now
	}
	return record.Verify(secret, now)
}

// ActsAsCompliance reports whether the caller may manage legal holds (the
// holds module): a compliance account, by session or by a key not
// limited to channels.
func (p Principal) ActsAsCompliance() bool { return p.Role == RoleCompliance && !p.Limited() }

// FreshSession is how recent the sign-in of the browser session must be
// that creates a credential, changes a role or the sign-on, or deletes
// its own account, so a session left open on a shared computer cannot do
// it (docs/explanation/security.md).
const FreshSession = 10 * time.Minute

// fresh refuses a caller that is no browser session signed in within
// FreshSession.
func (s *Service) fresh(p Principal) error {
	if p.ViaKey() || p.SignedInAt.IsZero() || s.now().Sub(p.SignedInAt) > FreshSession {
		return ErrSignInAgain
	}
	return nil
}
