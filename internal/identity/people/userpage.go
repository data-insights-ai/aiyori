// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// maxUserText is the longest text the accounts are searched for, as long
// as a name.
const maxUserText = 100

// UserQuery asks for a page of the accounts by display name: those whose
// name or address contains Text (all when empty), of one of Kinds and of
// Role (all when empty), after Cursor (the Next of the page before; empty for the first).
type UserQuery struct {
	Text   string
	Kinds  []identity.Kind
	Role   identity.Role
	Cursor string
	Limit  int
}

// UserKey is an account's place in the order by name: what a cursor
// carries, so a page continues behind it without looking an account up.
type UserKey struct {
	Name string
	ID   uuid.UUID
}

// UserListing is a UserQuery as the store answers it, behind After when it
// is not nil.
type UserListing struct {
	Text  string
	Kinds []identity.Kind
	Role  identity.Role
	After *UserKey
	Limit int
}

// UserPage is one page of the accounts and the cursor of the next, empty
// after the last.
type UserPage struct {
	Items []identity.User
	Next  string
}

const (
	defaultUserLimit = 50
	maxUserLimit     = 200
)

// Users lists the accounts by display name, a page at a time, searched by
// name or address; only admins may.
func (s *Service) Users(ctx context.Context, q UserQuery) (UserPage, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return UserPage{}, err
	}
	l, err := userListing(q)
	if err != nil {
		return UserPage{}, err
	}
	limit := defaultUserLimit
	if q.Limit > 0 {
		limit = min(q.Limit, maxUserLimit)
	}
	l.Limit = limit + 1
	users, err := s.store.ListUsersPage(ctx, l)
	if err != nil {
		return UserPage{}, fmt.Errorf("list accounts: %w", err)
	}
	if err := s.withGuestEnds(ctx, users); err != nil {
		return UserPage{}, err
	}
	if err := withManagers(ctx, s.store, users); err != nil {
		return UserPage{}, err
	}
	if len(users) <= limit {
		return UserPage{Items: users}, nil
	}
	last := users[limit-1]
	return UserPage{Items: users[:limit], Next: base64.RawURLEncoding.EncodeToString([]byte(last.ID.String() + last.DisplayName))}, nil
}

// User is one account by id as Users lists it; only admins may, as for
// the list.
func (s *Service) User(ctx context.Context, id uuid.UUID) (identity.User, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return identity.User{}, err
	}
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return identity.User{}, err
	}
	one := []identity.User{u}
	if err := s.withGuestEnds(ctx, one); err != nil {
		return identity.User{}, err
	}
	if err := withManagers(ctx, s.store, one); err != nil {
		return identity.User{}, err
	}
	return one[0], nil
}

// userListing checks a query and reads its cursor: the last account's id
// (36 characters) and then its name.
func userListing(q UserQuery) (UserListing, error) {
	l := UserListing{Text: strings.TrimSpace(q.Text), Kinds: q.Kinds, Role: q.Role}
	if l.Role != "" && !l.Role.Valid() {
		return l, fmt.Errorf("%w: role: one of admin, member, guest", identity.ErrInvalidInput)
	}
	for _, k := range l.Kinds {
		if k != identity.KindPerson && k != identity.KindService && k != identity.KindAssistant {
			return l, fmt.Errorf("%w: kind: one of person, agent, workflow, system", identity.ErrInvalidInput)
		}
	}
	if utf8.RuneCountInString(l.Text) > maxUserText || !plainText(l.Text) {
		return l, fmt.Errorf("%w: q: at most %d characters", identity.ErrInvalidInput, maxUserText)
	}
	if q.Cursor == "" {
		return l, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(q.Cursor)
	bad := paging.InvalidCursor(identity.ErrInvalidInput)
	if err != nil || len(raw) < 37 || !plainText(string(raw)) {
		return l, bad
	}
	id, err := uuid.Parse(string(raw[:36]))
	name := string(raw[36:])
	if err != nil || utf8.RuneCountInString(name) > maxUserText {
		return l, bad
	}
	l.After = &UserKey{Name: name, ID: id}
	return l, nil
}

// plainText tells whether text can reach the database as given: valid
// UTF-8 without NUL, which PostgreSQL refuses (a 500 otherwise).
func plainText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// withGuestEnds sets when each guest's access ends, for the admins' list.
func (s *Service) withGuestEnds(ctx context.Context, users []identity.User) error {
	var ids []uuid.UUID
	for _, u := range users {
		if u.Role == identity.RoleGuest {
			ids = append(ids, u.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	guests, err := s.store.GuestsOf(ctx, ids)
	if err != nil {
		return fmt.Errorf("read guests: %w", err)
	}
	for _, g := range guests {
		for i := range users {
			if users[i].ID == g.UserID {
				users[i].GuestUntil = &g.ExpiresAt
			}
		}
	}
	return nil
}

// withManagers names the identity provider of each managed account
// (provisioning, docs/explanation/provisioning.md), for the mark beside its name.
func withManagers(ctx context.Context, store Store, users []identity.User) error {
	ids := make([]uuid.UUID, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	managed, err := store.Managers(ctx, ids)
	if err != nil {
		return fmt.Errorf("read the managed accounts: %w", err)
	}
	for i := range users {
		m := managed[users[i].ID]
		users[i].ManagedBy, users[i].TitleManaged = m.Provider, m.Title
	}
	return withConnections(ctx, store, users)
}

// withConnections marks the service accounts of provisioning
// connections, whose keys only the connection makes: one per sign-on
// provider at most, so the list is read whole.
func withConnections(ctx context.Context, store Store, users []identity.User) error {
	if !slices.ContainsFunc(users, func(u identity.User) bool { return u.Kind == identity.KindService }) {
		return nil
	}
	connections, err := store.ProvisioningAccounts(ctx)
	if err != nil {
		return fmt.Errorf("read the provisioning connections: %w", err)
	}
	for i := range users {
		for _, c := range connections {
			if c.AccountID == users[i].ID {
				users[i].Provisions = &identity.ProviderRef{ID: c.ProviderID, Name: c.ProviderName}
			}
		}
	}
	return nil
}
