// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package identitytest has in-memory fakes of the identity module's ports,
// for the tests of the service and of the packages that use it.
package identitytest

import (
	"bytes"
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

// The store implements the people's port.
var _ people.Store = (*Store)(nil)

// Store is an in-memory identity.Store. InTx works on a copy that replaces
// the data only when fn succeeds, like a transaction.
type Store struct {
	mu   sync.Mutex
	data *data
	// endSignOnFails is the error the next EndSignOnSessions returns,
	// shared with the store's transactions.
	endSignOnFails *atomic.Pointer[error]
	// traced is what TraceLocks set, shared with the transactions.
	traced *atomic.Pointer[func(string)]
}

type data struct {
	users map[uuid.UUID]identity.User
	// disabledAt is when each disabled account was disabled.
	disabledAt map[uuid.UUID]time.Time
	// claimable are the accounts a sign-on may claim (SetClaimable).
	claimable map[uuid.UUID]bool
	// refusedAt is when the admins were last told of a refused sign-on
	// for each account (MarkSignOnRefused).
	refusedAt map[uuid.UUID]time.Time
	passkeys  map[uuid.UUID]identity.Passkey
	invites   map[uuid.UUID]identity.Invite
	sessions  map[uuid.UUID]identity.Session
	apiKeys   map[uuid.UUID]identity.APIKey
	// endedAt is when each revoked session and key was revoked.
	endedAt  map[uuid.UUID]time.Time
	prefs    map[uuid.UUID]identity.Preferences
	profiles map[uuid.UUID]identity.Profile
	// pictureVersions are the versions of the stored sign-on pictures.
	pictureVersions map[uuid.UUID]uuid.UUID
	guests          map[uuid.UUID]identity.Guest
	// acceptedBy is who accepted each invitation.
	acceptedBy map[uuid.UUID]uuid.UUID
	events     []identity.Event
	signOn     signOnData
	// erased are the accounts EraseUser ended, and when.
	erased map[uuid.UUID]time.Time
	// workspace and logo are values, so a clone copies them.
	workspace identity.Workspace
	logo      pictures.Logo
	// demo are the demo accounts, oldest first.
	demo []demoAccount
	// emergency are the emergency accounts, oldest first.
	emergency []uuid.UUID
	// provisioning are the connections by service account, managed the
	// accounts a provider manages.
	provisioning map[uuid.UUID]identity.ProvisioningAccount
	managed      map[uuid.UUID]identity.Managed
	// keyless are the service accounts that never hold a key.
	keyless map[uuid.UUID]bool
	// confirmed is when each account's address was confirmed by mail.
	confirmed map[uuid.UUID]time.Time
	// notices are the notices to send, by id.
	notices map[uuid.UUID]identity.Notice
	// hosts are the internal hosts by entry.
	hosts map[string]hosts.Host
	// oauth are the OAuth tables.
	oauth oauthData
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{endSignOnFails: new(atomic.Pointer[error]), traced: new(atomic.Pointer[func(string)]), data: &data{
		users: map[uuid.UUID]identity.User{}, disabledAt: map[uuid.UUID]time.Time{}, claimable: map[uuid.UUID]bool{},
		refusedAt: map[uuid.UUID]time.Time{}, passkeys: map[uuid.UUID]identity.Passkey{},
		invites: map[uuid.UUID]identity.Invite{}, sessions: map[uuid.UUID]identity.Session{},
		apiKeys:  map[uuid.UUID]identity.APIKey{},
		endedAt:  map[uuid.UUID]time.Time{},
		prefs:    map[uuid.UUID]identity.Preferences{},
		profiles: map[uuid.UUID]identity.Profile{}, pictureVersions: map[uuid.UUID]uuid.UUID{},
		guests: map[uuid.UUID]identity.Guest{}, acceptedBy: map[uuid.UUID]uuid.UUID{},
		workspace: DefaultWorkspace(), signOn: newSignOnData(),
		provisioning: map[uuid.UUID]identity.ProvisioningAccount{}, managed: map[uuid.UUID]identity.Managed{},
		keyless:   map[uuid.UUID]bool{},
		confirmed: map[uuid.UUID]time.Time{}, notices: map[uuid.UUID]identity.Notice{},
		hosts: map[string]hosts.Host{},
		oauth: newOAuthData(),
	}}
}

func (d *data) clone() *data {
	return &data{
		users: maps.Clone(d.users), disabledAt: maps.Clone(d.disabledAt), claimable: maps.Clone(d.claimable),
		refusedAt: maps.Clone(d.refusedAt), passkeys: maps.Clone(d.passkeys),
		invites: maps.Clone(d.invites), sessions: maps.Clone(d.sessions),
		apiKeys: maps.Clone(d.apiKeys), endedAt: maps.Clone(d.endedAt),
		prefs: maps.Clone(d.prefs), profiles: maps.Clone(d.profiles), pictureVersions: maps.Clone(d.pictureVersions),
		guests: maps.Clone(d.guests), acceptedBy: maps.Clone(d.acceptedBy),
		erased: maps.Clone(d.erased),
		events: slices.Clone(d.events), workspace: d.workspace, logo: d.logo, signOn: d.signOn.clone(), demo: slices.Clone(d.demo),
		emergency: slices.Clone(d.emergency), provisioning: maps.Clone(d.provisioning), managed: maps.Clone(d.managed),
		keyless:   maps.Clone(d.keyless),
		confirmed: maps.Clone(d.confirmed), notices: maps.Clone(d.notices), hosts: maps.Clone(d.hosts), oauth: d.oauth.clone()}
}

// InTx implements identity.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, identity.Store) error) error {
	s.mu.Lock()
	tx := &Store{data: s.data.clone(), endSignOnFails: s.endSignOnFails, traced: s.traced}
	s.mu.Unlock()
	if err := fn(ctx, tx); err != nil {
		return err
	}
	s.mu.Lock()
	s.data = tx.data
	s.mu.Unlock()
	return nil
}

func (s *Store) lock() func() { s.mu.Lock(); return s.mu.Unlock }

// TraceLocks calls fn with each lock and rules read a transaction takes
// (LockPasskey, LockAdmins, LockUser, SignOnRules), for a test of their order.
func (s *Store) TraceLocks(fn func(call string)) { s.traced.Store(&fn) }

func (s *Store) trace(call string) {
	if fn := s.traced.Load(); fn != nil {
		(*fn)(call)
	}
}

// InsertUser implements identity.Store.
func (s *Store) InsertUser(_ context.Context, u identity.User) error {
	defer s.lock()()
	for _, other := range s.data.users {
		if u.Email != "" && other.Email == u.Email {
			return identity.ErrConflict
		}
	}
	s.data.users[u.ID] = u
	return nil
}

// UserByID implements identity.Store.
func (s *Store) UserByID(_ context.Context, id uuid.UUID) (identity.User, error) {
	defer s.lock()()
	return found(s.data.users[id], s.data.users[id].ID == id)
}

// UserByHandle implements identity.Store.
func (s *Store) UserByHandle(_ context.Context, handle []byte) (identity.User, error) {
	defer s.lock()()
	return first(s.data.users, func(u identity.User) bool { return u.Kind == identity.KindPerson && bytes.Equal(u.Handle, handle) })
}

// UserByEmail implements identity.Store.
func (s *Store) UserByEmail(_ context.Context, email string) (identity.User, error) {
	defer s.lock()()
	return first(s.data.users, func(u identity.User) bool { return email != "" && u.Email == email })
}

// ListUsers implements identity.Store.
func (s *Store) ListUsers(context.Context) ([]identity.User, error) {
	defer s.lock()()
	return slices.SortedFunc(maps.Values(s.data.users), func(a, b identity.User) int {
		return cmp.Compare(a.DisplayName, b.DisplayName)
	}), nil
}

// EnabledWithRole implements identity.Store.
func (s *Store) EnabledWithRole(_ context.Context, role identity.Role) ([]uuid.UUID, error) {
	defer s.lock()()
	var ids []uuid.UUID
	for u := range maps.Values(s.data.users) {
		if u.Kind == identity.KindPerson && u.Role == role && !u.Disabled {
			ids = append(ids, u.ID)
		}
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids, nil
}

// ListUsersPage implements identity.Store, in PostgreSQL's order for
// plain names (byte order).
func (s *Store) ListUsersPage(_ context.Context, l people.UserListing) ([]identity.User, error) {
	defer s.lock()()
	text := strings.ToLower(l.Text)
	var out []identity.User
	for u := range maps.Values(s.data.users) {
		if (len(l.Kinds) == 0 || slices.Contains(l.Kinds, u.Kind)) && (l.Role == "" || u.Role == l.Role) &&
			(strings.Contains(strings.ToLower(u.DisplayName), text) || strings.Contains(strings.ToLower(u.Email), text)) &&
			(l.After == nil || cmp.Or(cmp.Compare(u.DisplayName, l.After.Name), u.ID.Compare(l.After.ID)) > 0) {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b identity.User) int {
		return cmp.Or(cmp.Compare(a.DisplayName, b.DisplayName), a.ID.Compare(b.ID))
	})
	return out[:min(l.Limit, len(out))], nil
}

// SearchUsers implements identity.Store.
func (s *Store) SearchUsers(_ context.Context, search people.Search, limit int) ([]identity.User, error) {
	defer s.lock()()
	var found []identity.User
	for u := range maps.Values(s.data.users) {
		if !u.Disabled && search.Matches(u) {
			found = append(found, u)
		}
	}
	slices.SortFunc(found, func(a, b identity.User) int {
		starts := func(u identity.User) bool { return strings.HasPrefix(strings.ToLower(u.DisplayName), search.Text) }
		if sa, sb := starts(a), starts(b); sa != sb {
			if sa {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.DisplayName, b.DisplayName), a.ID.Compare(b.ID))
	})
	return found[:min(limit, len(found))], nil
}

// MarkSignOnRefused implements signon.Store.
func (s *Store) MarkSignOnRefused(_ context.Context, id uuid.UUID, at, since time.Time) (bool, error) {
	defer s.lock()()
	last, told := s.data.refusedAt[id]
	if _, ok := s.data.users[id]; !ok || told && last.After(since) {
		return false, nil
	}
	s.data.refusedAt[id] = at
	return true, nil
}

// SetClaimable implements identity.Store.
func (s *Store) SetClaimable(_ context.Context, id uuid.UUID, claimable bool) error {
	defer s.lock()()
	if _, ok := s.data.users[id]; ok {
		s.data.claimable[id] = claimable
	}
	return nil
}

// Claimable implements identity.Store.
func (s *Store) Claimable(_ context.Context, id uuid.UUID) (bool, error) {
	defer s.lock()()
	if _, ok := s.data.users[id]; !ok {
		return false, identity.ErrNotFound
	}
	return s.data.claimable[id], nil
}

// SetUserDisabled implements identity.Store.
func (s *Store) SetUserDisabled(_ context.Context, id uuid.UUID, at *time.Time) error {
	defer s.lock()()
	u, ok := s.data.users[id]
	if !ok {
		return identity.ErrNotFound
	}
	u.Disabled = at != nil
	s.data.users[id] = u
	if at != nil {
		s.data.disabledAt[id] = *at
	} else {
		delete(s.data.disabledAt, id)
	}
	return nil
}

// InsertPasskey implements identity.Store.
func (s *Store) InsertPasskey(_ context.Context, p identity.Passkey) error {
	defer s.lock()()
	s.data.passkeys[p.ID] = p
	return nil
}

// PasskeysOfUser implements identity.Store.
func (s *Store) PasskeysOfUser(_ context.Context, userID uuid.UUID) ([]identity.Passkey, error) {
	defer s.lock()()
	var out []identity.Passkey
	for p := range maps.Values(s.data.passkeys) {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b identity.Passkey) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), bytes.Compare(a.ID[:], b.ID[:]))
	})
	return out, nil
}

// UpdatePasskeyUse implements identity.Store.
func (s *Store) UpdatePasskeyUse(_ context.Context, credentialID, credential []byte, at time.Time) error {
	defer s.lock()()
	for id, p := range s.data.passkeys {
		if bytes.Equal(p.Credential.ID, credentialID) {
			p.Credential.Data, p.LastUsedAt = credential, &at
			s.data.passkeys[id] = p
			return nil
		}
	}
	return identity.ErrNotFound
}

func found[T any](v T, ok bool) (T, error) {
	if !ok {
		var zero T
		return zero, identity.ErrNotFound
	}
	return v, nil
}

func first[K comparable, V any](m map[K]V, match func(V) bool) (V, error) {
	for v := range maps.Values(m) {
		if match(v) {
			return v, nil
		}
	}
	var zero V
	return zero, identity.ErrNotFound
}

// UsersByIDs implements identity.Store.
func (s *Store) UsersByIDs(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	defer s.lock()()
	var out []identity.User
	for _, id := range ids {
		if u, ok := s.data.users[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
}

// DisableAccountsOwnedBy implements identity.Store.
func (s *Store) DisableAccountsOwnedBy(_ context.Context, ownerID uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for id, u := range s.data.users {
		if u.OwnerID != nil && *u.OwnerID == ownerID && !u.Disabled {
			u.Disabled = true
			s.data.users[id], s.data.disabledAt[id] = u, at
			out = append(out, id)
		}
	}
	return out, nil
}

// ServiceAccountsOwnedBy implements identity.Store.
func (s *Store) ServiceAccountsOwnedBy(_ context.Context, ownerIDs ...uuid.UUID) ([]identity.User, error) {
	defer s.lock()()
	var out []identity.User
	for id, u := range s.data.users {
		if _, erased := s.data.erased[id]; !erased && u.Kind == identity.KindService && u.OwnerID != nil && slices.Contains(ownerIDs, *u.OwnerID) {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b identity.User) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID)) })
	return out, nil
}

// SetAssistantProfile implements identity.Store.
func (s *Store) SetAssistantProfile(_ context.Context, id uuid.UUID, displayName, initials string) error {
	defer s.lock()()
	u, ok := s.data.users[id]
	if !ok || u.Kind != identity.KindAssistant {
		return identity.ErrNotFound
	}
	u.DisplayName, u.Initials = displayName, initials
	s.data.users[id] = u
	return nil
}

// newestFirst returns the values that keep accepts, the latest by at first,
// and nil when there is none.
func newestFirst[K comparable, V any](m map[K]V, keep func(V) bool, at func(V) time.Time) []V {
	var out []V
	for v := range maps.Values(m) {
		if keep(v) {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b V) int { return at(b).Compare(at(a)) })
	return out
}
