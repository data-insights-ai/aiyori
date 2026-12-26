// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxDirectoryEntries is how many accounts one DirectoryEntries call names.
const MaxDirectoryEntries = 100

// Search limits: a search returns DefaultSearchLimit matches unless asked
// for fewer or more, at most MaxSearchLimit.
const (
	DefaultSearchLimit = 20
	MaxSearchLimit     = 50
	// MinSearchLength is the shortest query, in characters.
	MinSearchLength = 2
)

// Directory lists the enabled accounts for everyone signed in, to show
// names, titles and avatars and to pick whom to add or write to. It holds
// no addresses, so a member sees names and never emails (data
// minimization); a profile shows the address its account chose to show.
// A guest sees only the people it shares a channel with (docs/explanation/guests.md).
func (s *Service) Directory(ctx context.Context) ([]identity.Person, error) {
	p, users, err := s.seen(ctx)
	if err != nil {
		return nil, err
	}
	return s.entries(ctx, p, slices.DeleteFunc(users, func(u identity.User) bool { return u.Disabled }))
}

// Names are the display names of the accounts [Service.Directory] lists
// and of the disabled ones, for a check of texts: no answer holds them.
func (s *Service) Names(ctx context.Context) ([]string, error) {
	_, users, err := s.seen(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(users))
	for i, u := range users {
		names[i] = u.DisplayName
	}
	return names, nil
}

// seen are the accounts the caller may know of: every one, or for a guest
// the people it shares a channel with.
func (s *Service) seen(ctx context.Context) (identity.Principal, []identity.User, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, nil, err
	}
	seen, err := s.kernel.Seen(ctx, p)
	if err != nil {
		return identity.Principal{}, nil, err
	}
	var users []identity.User
	if seen != nil {
		users, err = s.store.UsersByIDs(ctx, seen)
	} else {
		users, err = s.store.ListUsers(ctx)
	}
	if err != nil {
		return identity.Principal{}, nil, fmt.Errorf("list accounts: %w", err)
	}
	return p, users, nil
}

// DirectoryEntries returns the directory entries of the accounts ids name,
// for everyone signed in, so names show without listing everyone. Unlike
// [Service.Directory] it keeps disabled accounts, marked and not addable,
// so their old messages keep a name; ids of no account are left out. A
// guest gets only the people it shares a channel with.
func (s *Service) DirectoryEntries(ctx context.Context, ids []uuid.UUID) ([]identity.Person, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 || len(ids) > MaxDirectoryEntries {
		return nil, fmt.Errorf("%w: id: 1 to %d accounts", identity.ErrInvalidInput, MaxDirectoryEntries)
	}
	seen, err := s.kernel.Seen(ctx, p)
	if err != nil {
		return nil, err
	}
	if seen != nil {
		ids = slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !slices.Contains(seen, id) })
	}
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read accounts: %w", err)
	}
	return s.entries(ctx, p, users)
}

// SearchDirectory finds enabled accounts for everyone signed in, for a
// picker: those whose name or a word of it starts with query, or whose
// address is query, ignoring case. Only a caller acting as admin, who
// lists every address anyway, matches the start of an address: for anyone
// else it would be an oracle that spells addresses out letter by letter.
// The complete address still tells whoever knows it whose account it is,
// by name; accepted, so people can be found by the address they were
// given (docs/explanation/security.md, A.5.15). Like [Service.Directory]
// it returns names, never addresses, and whether the caller may add each
// one ([Service.Addable]). A query has at least MinSearchLength characters. A
// guest finds only the people it shares a channel with, in the query.
func (s *Service) SearchDirectory(ctx context.Context, query string, limit int) ([]identity.Person, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	text := strings.ToLower(strings.TrimSpace(query))
	if n := utf8.RuneCountInString(text); n < MinSearchLength || n > 100 || !plainText(query) {
		return nil, fmt.Errorf("%w: q: 2 to 100 characters", identity.ErrInvalidInput)
	}
	if limit <= 0 {
		limit = DefaultSearchLimit
	}
	seen, err := s.kernel.Seen(ctx, p)
	if err != nil {
		return nil, err
	}
	users, err := s.store.SearchUsers(ctx, Search{Text: text, EmailPrefix: p.ActsAsAdmin(), Only: seen}, min(limit, MaxSearchLimit))
	if err != nil {
		return nil, fmt.Errorf("search accounts: %w", err)
	}
	return s.entries(ctx, p, users)
}

// entries are users as the directory shows them to p: name, initials,
// title and avatar, and whether p may add each. The time zone is for the
// server's own use (an assistant's times for the person it works for); no
// answer of the API shows it.
func (s *Service) entries(ctx context.Context, p identity.Principal, users []identity.User) ([]identity.Person, error) {
	ids := make([]uuid.UUID, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	profiles, err := s.store.ProfilesOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read profiles: %w", err)
	}
	byUser := make(map[uuid.UUID]identity.Profile, len(profiles))
	for _, pr := range profiles {
		byUser[pr.UserID] = pr
	}
	out := make([]identity.Person, len(users))
	for i, u := range users {
		pr := byUser[u.ID]
		out[i] = identity.Person{
			ID: u.ID, Kind: u.Kind, DisplayName: u.DisplayName, Initials: u.Initials, Disabled: u.Disabled,
			UserID: u.ID, Title: pr.Title, TimeZone: pr.TimeZone, Avatar: pr.Avatar, Addable: !u.Disabled && identity.AddableBy(p, u),
			Directable: !u.Disabled && identity.DirectableBy(p, u), OwnerID: u.OwnerID,
		}
	}
	return out, nil
}

// Search is a directory search: Text (lowercase) is the start of a name or
// of a word of it, or a complete address; with EmailPrefix also the start
// of an address. Only, when not nil, keeps the accounts it names (a
// guest's co-members).
type Search struct {
	Text        string
	EmailPrefix bool
	Only        []uuid.UUID
}

// Matches reports whether the account u is found by the search. The postgres
// store's SearchUsers query asks the same.
func (s Search) Matches(u identity.User) bool {
	if s.Only != nil && !slices.Contains(s.Only, u.ID) {
		return false
	}
	name := strings.ToLower(u.DisplayName)
	switch {
	case strings.HasPrefix(name, s.Text), strings.Contains(name, " "+s.Text):
		return true
	case u.Email == "":
		return false
	case s.EmailPrefix:
		return strings.HasPrefix(u.Email, s.Text)
	default:
		return u.Email == s.Text
	}
}
