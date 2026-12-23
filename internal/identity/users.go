// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"
)

// Describe is what each of users is (ADR 0040): a person; an assistant
// a hosted agent; a service account what the invocations module derives
// (Runtimes), an external agent without it.
func (s *Service) Describe(ctx context.Context, users []User) (map[uuid.UUID]Described, error) {
	out := make(map[uuid.UUID]Described, len(users))
	var services []uuid.UUID
	for _, u := range users {
		switch u.Kind {
		case KindAssistant:
			out[u.ID] = Described{Party: PartyAgent, Runtime: RuntimeHosted}
		case KindService:
			out[u.ID] = Described{Party: PartyAgent, Runtime: RuntimeExternal}
			services = append(services, u.ID)
		default:
			out[u.ID] = Described{Party: PartyPerson}
		}
	}
	if s.runtimes == nil || len(services) == 0 {
		return out, nil
	}
	derived, err := s.runtimes.DescribeServices(ctx, services)
	if err != nil {
		return nil, fmt.Errorf("describe the agents: %w", err)
	}
	for _, id := range services {
		if d, ok := derived[id]; ok {
			out[id] = d
		}
	}
	return out, nil
}

// WrongRuntime is ErrWrongRuntime when id is an agent of another runtime
// than want that the caller manages, as an admin or its owner, and nil
// otherwise, so the module that asks answers as before (ErrNotFound) for
// anyone else and for every account that is no agent. A module asks it
// only once it found no agent of its own runtime by id.
func (s *Service) WrongRuntime(ctx context.Context, id uuid.UUID, want Runtime) error {
	p, err := PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	u, err := s.store.UserByID(ctx, id)
	switch {
	case errors.Is(err, ErrNotFound):
		return nil
	case err != nil:
		return err
	case !p.ActsAsAdmin() && (u.OwnerID == nil || *u.OwnerID != p.UserID):
		return nil
	}
	described, err := s.Describe(ctx, []User{u})
	if err != nil {
		return err
	}
	if d := described[u.ID]; d.Agent() && d.Runtime != want {
		return ErrWrongRuntime
	}
	return nil
}

// Me returns the caller's account.
func (s *Service) Me(ctx context.Context) (User, error) {
	p, err := PrincipalFrom(ctx)
	if err != nil {
		return User{}, err
	}
	return s.store.UserByID(ctx, p.UserID)
}

// Active returns ErrNotFound unless every id is an enabled account; it
// checks no caller (realtime asks it for the account of a connection).
func (s *Service) Active(ctx context.Context, ids []uuid.UUID) error {
	enabled, err := s.ActiveOf(ctx, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !slices.Contains(enabled, id) {
			return ErrNotFound
		}
	}
	return nil
}

// ActiveOf returns those of ids that are enabled accounts, in their order
// and without repeats, in one lookup however many ids there are. Like
// Active it checks no caller.
func (s *Service) ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.enabledOf(ctx, ids, func(User) bool { return true })
}

// PeopleOf returns those of ids that are enabled accounts of people, in
// their order and without repeats, in one lookup: service accounts and
// assistants read nothing a notification would tell them. Like Active it
// checks no caller.
func (s *Service) PeopleOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.enabledOf(ctx, ids, func(u User) bool { return u.Kind == KindPerson })
}

// InsidersOf returns those of ids that are enabled people of the
// organization, guests left out (docs/explanation/guests.md), in their order and without
// repeats: who may be in a group. It checks no caller.
func (s *Service) InsidersOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.enabledOf(ctx, ids, func(u User) bool { return u.Kind == KindPerson && u.Role != RoleGuest })
}

// RolesOf returns the roles of those of ids that are enabled accounts, in
// one lookup however many ids there are: whose access holds, and whose as
// an admin. Like Active it checks no caller.
func (s *Service) RolesOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Role, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Role, len(users))
	for _, u := range users {
		if !u.Disabled {
			out[u.ID] = u.Role
		}
	}
	return out, nil
}

// enabledOf returns those of ids that are enabled accounts that keep
// holds for, in their order and without repeats.
func (s *Service) enabledOf(ctx context.Context, ids []uuid.UUID, keep func(User) bool) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	kept := make(map[uuid.UUID]bool, len(users))
	for _, u := range users {
		if !u.Disabled && keep(u) {
			kept[u.ID] = true
		}
	}
	var out []uuid.UUID
	for _, id := range ids {
		if kept[id] {
			out = append(out, id)
			delete(kept, id) // each once
		}
	}
	return out, nil
}

// Addable returns ErrNotFound unless the caller may bring every id into a
// channel: an enabled account that is no assistant or service account of
// another person (AddableBy). A person's assistant is added only by its
// owner or an admin, so nobody puts someone else's assistant (and later
// its owner's tools and budget) into a channel. A person's service account
// is added only by its owner, so it reads no channel its owner does not.
// The organization's assistants are added by anyone, like a person: their
// runs in a channel are the channel side's
// (docs/explanation/assistants.md#who-pays). Chat asks it before adding
// members. A guest brings in only the people it shares a channel with (docs/explanation/guests.md), which bounds its direct conversations.
func (s *Service) Addable(ctx context.Context, ids []uuid.UUID) error {
	return s.bringable(ctx, ids, AddableBy)
}

// Directable is Addable for a direct conversation (DirectableBy): a
// person's service account too, which anyone may write to. Chat asks it
// before opening one.
func (s *Service) Directable(ctx context.Context, ids []uuid.UUID) error {
	return s.bringable(ctx, ids, DirectableBy)
}

func (s *Service) bringable(ctx context.Context, ids []uuid.UUID, may func(Principal, User) bool) error {
	p, err := PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	seen, err := s.seen(ctx, p)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if seen != nil && !slices.Contains(seen, id) {
			return ErrNotFound
		}
		u, err := s.store.UserByID(ctx, id)
		if err != nil {
			return err
		}
		if u.Disabled || !may(p, u) {
			return ErrNotFound
		}
	}
	return nil
}

// AddableBy reports whether p may bring u into a channel: a person's
// assistant only for its owner and admins, a person's service account only
// for its owner.
func AddableBy(p Principal, u User) bool {
	switch {
	case u.OwnerID == nil || *u.OwnerID == p.UserID:
		return true
	case u.Kind == KindService:
		return false
	default:
		return p.ActsAsAdmin()
	}
}

// DirectableBy reports whether p may open a direct conversation with u:
// as AddableBy, and with any person's service account, whose "owned by"
// names whose tool reads it (docs/explanation/security.md).
func DirectableBy(p Principal, u User) bool {
	return AddableBy(p, u) || u.Kind == KindService
}

// Kinds returns the kind of every id that is an account; chat marks an
// assistant's messages with it. It checks no caller.
func (s *Service) Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Kind, error) {
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("look up accounts: %w", err)
	}
	out := make(map[uuid.UUID]Kind, len(users))
	for _, u := range users {
		out[u.ID] = u.Kind
	}
	return out, nil
}

// Guests returns those of ids that are guests (docs/explanation/guests.md), disabled ones
// too; chat keeps them out of public channels and the audiences that
// read them. It checks no caller.
func (s *Service) Guests(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("look up accounts: %w", err)
	}
	var out []uuid.UUID
	for _, u := range users {
		if u.Role == RoleGuest {
			out = append(out, u.ID)
		}
	}
	return out, nil
}

// Manages returns those of ids that are assistants the caller manages,
// disabled ones too: their own, or every assistant for an admin, as the
// Assistants page shows them. Chat tells the author of a message that a
// disabled assistant did not answer only then, so a mention never reveals
// an account the caller cannot see.
func (s *Service) Manages(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	p, err := PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("look up accounts: %w", err)
	}
	var out []uuid.UUID
	for _, u := range users {
		if u.Kind == KindAssistant && (p.ActsAsAdmin() || u.OwnerID != nil && *u.OwnerID == p.UserID) {
			out = append(out, u.ID)
		}
	}
	return out, nil
}

// AdminIDs returns the enabled people of role admin: what a deleted
// account leaves behind is handed to them (its channels), and they are
// told that an observer paused for billing or of an assistant's
// feedback. It checks no caller.
func (s *Service) AdminIDs(ctx context.Context) ([]uuid.UUID, error) {
	return s.store.EnabledWithRole(ctx, RoleAdmin)
}

// ComplianceIDs returns the enabled people of role compliance, who are
// told of every change of a legal hold. It checks no caller.
func (s *Service) ComplianceIDs(ctx context.Context) ([]uuid.UUID, error) {
	return s.store.EnabledWithRole(ctx, RoleCompliance)
}

// ServiceAccountsOwnedBy returns the ids of the person's own service
// accounts, disabled ones too. It checks no caller.
func (s *Service) ServiceAccountsOwnedBy(ctx context.Context, ownerID uuid.UUID) ([]uuid.UUID, error) {
	owned, err := s.store.ServiceAccountsOwnedBy(ctx, ownerID)
	if err != nil {
		return nil, fmt.Errorf("look up service accounts: %w", err)
	}
	ids := make([]uuid.UUID, len(owned))
	for i, u := range owned {
		ids[i] = u.ID
	}
	return ids, nil
}

// ServiceAccountsOf is ServiceAccountsOwnedBy for many people, by owner, in
// one lookup; chat takes the accounts out of a channel their owners leave.
func (s *Service) ServiceAccountsOf(ctx context.Context, ownerIDs []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	owned, err := s.store.ServiceAccountsOwnedBy(ctx, ownerIDs...)
	if err != nil {
		return nil, fmt.Errorf("look up service accounts: %w", err)
	}
	of := map[uuid.UUID][]uuid.UUID{}
	for _, u := range owned {
		of[*u.OwnerID] = append(of[*u.OwnerID], u.ID)
	}
	return of, nil
}

// ServiceAccountOwner returns the owner of a person's service account,
// the zero UUID for any other account; chat lets it join only a channel
// its owner is in. It checks no caller.
func (s *Service) ServiceAccountOwner(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("look up account: %w", err)
	}
	if u.Kind != KindService || u.OwnerID == nil {
		return uuid.UUID{}, nil
	}
	return *u.OwnerID, nil
}

// Parties returns what each of ids that is an account is to the API
// (Describe); chat marks a message's author with it. It checks no caller.
func (s *Service) Parties(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Party, error) {
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("look up accounts: %w", err)
	}
	described, err := s.Describe(ctx, users)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Party, len(described))
	for id, d := range described {
		out[id] = d.Party
	}
	return out, nil
}

// RuntimeTeller tells whether an id is an agent of another runtime than
// want that the caller manages (Service.WrongRuntime).
type RuntimeTeller interface {
	WrongRuntime(ctx context.Context, id uuid.UUID, want Runtime) error
}

// OrWrongRuntime is err of an operation only an agent of runtime want
// has, as a module that found no such agent by id answers it (notFound):
// ErrWrongRuntime instead where id is an agent of the other runtime the
// caller manages (r, nil for none), err otherwise.
func OrWrongRuntime(ctx context.Context, r RuntimeTeller, id uuid.UUID, want Runtime, err, notFound error) error {
	if !errors.Is(err, notFound) || r == nil {
		return err
	}
	if wrong := r.WrongRuntime(ctx, id, want); wrong != nil {
		return wrong
	}
	return err
}
