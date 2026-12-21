// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/passkeys"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// The store implements the people's port.
var _ people.Store = (*Store)(nil)

func toUser(u gen.IdentityUser) identity.User {
	return identity.User{
		ID: u.ID, Kind: identity.Kind(u.Kind), Email: maybe.Value(u.Email), CreatedBy: u.CreatedBy, DisplayName: u.DisplayName, Initials: maybe.Value(u.Initials),
		Role: identity.Role(u.Role), Handle: u.WebauthnHandle, CreatedAt: u.CreatedAt, OwnerID: u.OwnerID, Disabled: u.DisabledAt != nil,
		EmailConfirmed: u.EmailConfirmedAt != nil,
	}
}

// fromAccount is an account read without its address and handle.
func fromAccount(a gen.IdentityAccount) identity.User {
	return toUser(gen.IdentityUser{
		ID: a.ID, Kind: a.Kind, DisplayName: a.DisplayName, Initials: a.Initials, Role: a.Role,
		OwnerID: a.OwnerID, CreatedBy: a.CreatedBy, CreatedAt: a.CreatedAt, DisabledAt: a.DisabledAt,
	})
}

func toPasskey(p gen.IdentityPasskey) identity.Passkey {
	return identity.Passkey{
		ID: p.ID, UserID: p.UserID, Credential: identity.Credential{ID: p.CredentialID, Data: p.Credential},
		Name: p.Name, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt,
	}
}

// InsertUser implements identity.Store.
func (s *Store) InsertUser(ctx context.Context, u identity.User) error {
	return unique(s.q(ctx).InsertUser(ctx, gen.InsertUserParams{
		ID: u.ID, Kind: string(u.Kind), Email: nonZero(u.Email), DisplayName: u.DisplayName, Initials: nonZero(u.Initials),
		Role: string(u.Role), WebauthnHandle: u.Handle, OwnerID: u.OwnerID, CreatedBy: u.CreatedBy, CreatedAt: u.CreatedAt,
	}), identity.ErrConflict)
}

// UserByID implements identity.Store.
func (s *Store) UserByID(ctx context.Context, id uuid.UUID) (identity.User, error) {
	if s.accountsOnly {
		a, err := s.q(ctx).AccountByID(ctx, id)
		return fromAccount(a), notFound(err)
	}
	u, err := s.q(ctx).UserByID(ctx, id)
	return toUser(u), notFound(err)
}

// UserByHandle implements identity.Store.
func (s *Store) UserByHandle(ctx context.Context, handle []byte) (identity.User, error) {
	u, err := s.q(ctx).UserByHandle(ctx, handle)
	return toUser(u), notFound(err)
}

// UserByEmail implements identity.Store.
func (s *Store) UserByEmail(ctx context.Context, email string) (identity.User, error) {
	u, err := s.q(ctx).UserByEmail(ctx, &email)
	return toUser(u), notFound(err)
}

// ListUsers implements identity.Store.
func (s *Store) ListUsers(ctx context.Context) ([]identity.User, error) {
	if s.accountsOnly {
		rows, err := s.q(ctx).ListAccounts(ctx)
		return mapAll(rows, fromAccount), err
	}
	rows, err := s.q(ctx).ListUsers(ctx)
	return mapAll(rows, toUser), err
}

// EnabledWithRole implements identity.Store, from the index
// users_enabled_role; the work role reads the accounts view on it.
func (s *Store) EnabledWithRole(ctx context.Context, role identity.Role) ([]uuid.UUID, error) {
	if s.accountsOnly {
		return s.q(ctx).EnabledAccountsWithRole(ctx, string(role))
	}
	return s.q(ctx).EnabledWithRole(ctx, string(role))
}

// ListUsersPage implements identity.Store. The work role's accounts-only
// store does not list pages: only admins do, through the api.
func (s *Store) ListUsersPage(ctx context.Context, l people.UserListing) ([]identity.User, error) {
	if s.accountsOnly {
		return nil, errAccountsOnly
	}
	params := gen.UsersPageParams{Kinds: kindStrings(l.Kinds), Role: string(l.Role), RowLimit: safecast.IntToInt32(min(l.Limit, 1000))}
	if l.Text != "" {
		params.Pattern = "%" + likeEscaper.Replace(l.Text) + "%"
	}
	if l.After != nil {
		params.Continues, params.AfterName, params.AfterID = true, l.After.Name, l.After.ID
	}
	rows, err := s.q(ctx).UsersPage(ctx, params)
	return mapAll(rows, toUser), err
}

// errAccountsOnly is what an accounts-only store answers to a read it
// does not make.
var errAccountsOnly = errors.New("identity store: not for the accounts-only store")

// InsertPasskey implements identity.Store. The credential data is the
// Authenticator's JSON.
func (s *Store) InsertPasskey(ctx context.Context, p identity.Passkey) error {
	return s.q(ctx).InsertPasskey(ctx, gen.InsertPasskeyParams{
		ID: p.ID, UserID: p.UserID, CredentialID: p.Credential.ID, Credential: p.Credential.Data,
		Name: p.Name, CreatedAt: p.CreatedAt,
	})
}

// PasskeysOfUser implements identity.Store.
func (s *Store) PasskeysOfUser(ctx context.Context, userID uuid.UUID) ([]identity.Passkey, error) {
	rows, err := s.q(ctx).PasskeysOfUser(ctx, userID)
	return mapAll(rows, toPasskey), err
}

// LockUser implements identity.Store.
func (s *Store) LockUser(ctx context.Context, userID uuid.UUID) error {
	_, err := s.q(ctx).LockUser(ctx, userID)
	return notFound(err)
}

// The store implements the passkeys part's port.
var _ passkeys.Store = (*Store)(nil)

// LockPasskey implements passkeys.Store.
func (s *Store) LockPasskey(ctx context.Context, id, userID uuid.UUID) error {
	_, err := s.q(ctx).LockPasskey(ctx, gen.LockPasskeyParams{ID: id, UserID: userID})
	return notFound(err)
}

// DeletePasskey implements passkeys.Store.
func (s *Store) DeletePasskey(ctx context.Context, id, userID uuid.UUID) error {
	rows, err := s.q(ctx).DeletePasskey(ctx, gen.DeletePasskeyParams{ID: id, UserID: userID})
	return one(rows, err, identity.ErrNotFound)
}

// UpdatePasskeyUse implements identity.Store.
func (s *Store) UpdatePasskeyUse(ctx context.Context, credentialID, credential []byte, at time.Time) error {
	rows, err := s.q(ctx).UpdatePasskeyUse(ctx, gen.UpdatePasskeyUseParams{CredentialID: credentialID, Credential: credential, LastUsedAt: &at})
	return one(rows, err, identity.ErrNotFound)
}

func mapAll[A, B any](in []A, f func(A) B) []B {
	out := make([]B, len(in))
	for i, a := range in {
		out[i] = f(a)
	}
	return out
}

// SearchUsers implements identity.Store. The text goes into LIKE
// patterns, so its wildcards are escaped there.
func (s *Store) SearchUsers(ctx context.Context, search people.Search, limit int) ([]identity.User, error) {
	rows, err := s.q(ctx).SearchUsers(ctx, gen.SearchUsersParams{
		Prefix: likeEscaper.Replace(search.Text), Text: search.Text, EmailPrefix: search.EmailPrefix, OnlySome: search.Only != nil, OnlyIds: search.Only,
		MaxRows: safecast.IntToInt32(min(limit, people.MaxSearchLimit))})
	return mapAll(rows, toUser), err
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// SetUserDisabled implements identity.Store.
func (s *Store) SetUserDisabled(ctx context.Context, id uuid.UUID, at *time.Time) error {
	rows, err := s.q(ctx).SetUserDisabled(ctx, gen.SetUserDisabledParams{ID: id, DisabledAt: at})
	return one(rows, err, identity.ErrNotFound)
}

// MarkSignOnRefused implements signon.Store.
func (s *Store) MarkSignOnRefused(ctx context.Context, id uuid.UUID, at, since time.Time) (bool, error) {
	rows, err := s.q(ctx).MarkSignOnRefused(ctx, gen.MarkSignOnRefusedParams{ID: id, At: &at, Since: &since})
	return rows == 1, err
}

// SetClaimable implements identity.Store.
func (s *Store) SetClaimable(ctx context.Context, id uuid.UUID, claimable bool) error {
	return s.q(ctx).SetClaimable(ctx, gen.SetClaimableParams{ID: id, Claimable: claimable})
}

// Claimable implements identity.Store.
func (s *Store) Claimable(ctx context.Context, id uuid.UUID) (bool, error) {
	claimable, err := s.q(ctx).Claimable(ctx, id)
	return claimable, notFound(err)
}

// UsersByIDs implements identity.Store.
func (s *Store) UsersByIDs(ctx context.Context, ids []uuid.UUID) ([]identity.User, error) {
	if s.accountsOnly {
		rows, err := s.q(ctx).AccountsByIDs(ctx, ids)
		return mapAll(rows, fromAccount), err
	}
	rows, err := s.q(ctx).UsersByIDs(ctx, ids)
	return mapAll(rows, toUser), err
}

// DisableAccountsOwnedBy implements identity.Store.
func (s *Store) DisableAccountsOwnedBy(ctx context.Context, ownerID uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).DisableAccountsOwnedBy(ctx, gen.DisableAccountsOwnedByParams{OwnerID: new(ownerID), DisabledAt: new(at)})
}

// SetAssistantProfile implements identity.Store.
func (s *Store) SetAssistantProfile(ctx context.Context, id uuid.UUID, displayName, initials string) error {
	rows, err := s.q(ctx).SetAssistantProfile(ctx, gen.SetAssistantProfileParams{ID: id, DisplayName: displayName, Initials: new(initials)})
	return one(rows, err, identity.ErrNotFound)
}

// nonZero is nil for the zero value ("", the zero uuid), for the columns
// that are NULL for some kinds.
func nonZero[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

// Admission implements identity.Store.
func (s *Store) Admission(ctx context.Context, userID uuid.UUID, keyID, sessionID *uuid.UUID) (identity.Admission, error) {
	r, err := s.q(ctx).Admission(ctx, gen.AdmissionParams{UserID: userID, Key: keyID, Session: sessionID})
	if err != nil {
		return identity.Admission{}, notFound(err)
	}
	a := identity.Admission{User: toUser(r.IdentityUser), GuestEnds: r.GuestEndsAt}
	if r.KeyID != nil {
		a.Key = &identity.APIKey{ID: *r.KeyID, UserID: userID, ExpiresAt: *r.KeyExpiresAt, Revoked: r.KeyRevokedAt != nil, ClientID: r.KeyClientID}
	}
	if r.SessionID != nil {
		a.Session = &identity.Session{
			ID: *r.SessionID, UserID: userID, ExpiresAt: *r.SessionExpiresAt, LastSeenAt: *r.SessionLastSeenAt, Revoked: r.SessionRevokedAt != nil,
		}
	}
	return a, nil
}

// ServiceAccountsOwnedBy implements identity.Store. The api's login may
// not read identity.accounts, the work role only that view.
func (s *Store) ServiceAccountsOwnedBy(ctx context.Context, ownerID uuid.UUID) ([]identity.User, error) {
	if s.accountsOnly {
		rows, err := s.q(ctx).ServiceAccountsOwnedByForWork(ctx, new(ownerID))
		return mapAll(rows, fromAccount), err
	}
	rows, err := s.q(ctx).ServiceAccountsOwnedBy(ctx, new(ownerID))
	return mapAll(rows, toUser), err
}

// kindStrings are kinds as the query takes them; none matches every kind.
func kindStrings(kinds []identity.Kind) []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = string(k)
	}
	return out
}
