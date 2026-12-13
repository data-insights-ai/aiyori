// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package people is the People step of an import: the people of a run's
// archive, each with a suggestion analysis made, and where an admin
// chooses that each goes (an account here, a new account or none) before
// the run starts; the run imports exactly that (imports.Mapping).
package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Store keeps a run's people beside its run; internal/postgres implements
// it. A lookup that finds nothing returns imports.ErrNotFound.
type Store interface {
	// InTx runs fn with a Store whose writes and events commit together.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	Run(ctx context.Context, id uuid.UUID) (imports.Run, error)
	RunForUpdate(ctx context.Context, id uuid.UUID) (imports.Run, error)
	// AddPeople stores people once each; one stored already stays.
	AddPeople(ctx context.Context, runID uuid.UUID, ps []Person) error
	// PeoplePage lists people by username after after, of team or of none
	// (deactivated, who go with any team) when team is set.
	PeoplePage(ctx context.Context, runID uuid.UUID, team, after string, limit int) ([]Person, error)
	PeopleNamed(ctx context.Context, runID uuid.UUID, usernames []string) (map[string]Person, error)
	// Claimed tells which of ids a person of the run other than except is
	// preselected for, kept on or hinted at: true when kept.
	Claimed(ctx context.Context, runID uuid.UUID, ids []uuid.UUID, except []string) (map[uuid.UUID]bool, error)
	// Unclaim takes ids from the suggestions of the run's people: one
	// preselected is skipped, a hint goes; kept people and admins'
	// choices stay.
	Unclaim(ctx context.Context, runID uuid.UUID, ids []uuid.UUID) error
	// MapPeople stores admins' choices; a kept person stays.
	MapPeople(ctx context.Context, runID uuid.UUID, ms []Mapping) error
	// SuggestedAccounts lists the accounts people of the run are
	// preselected for that no admin chose.
	SuggestedAccounts(ctx context.Context, runID uuid.UUID) ([]uuid.UUID, error)
	// Withdraw skips the people preselected for ids that no admin chose,
	// each with their account as an address hint when it is in hinted, and
	// counts them.
	Withdraw(ctx context.Context, runID uuid.UUID, ids, hinted []uuid.UUID) (int, error)
	// KeepPerson makes a person the run imported kept.
	KeepPerson(ctx context.Context, runID uuid.UUID, username string) error
	DeletePeople(ctx context.Context, runID uuid.UUID) error
	// Updated tells the admins that a run changed (import.updated); in InTx.
	Updated(ctx context.Context, runID uuid.UUID) error
}

// Accounts is what the step needs of identity: the accounts people may go
// to (people who are members or admins), all of them to match people,
// and those of ids to name or check them.
type Accounts interface {
	ImportTargets(ctx context.Context) ([]identity.User, error)
	ImportTargetsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error)
}

// Audit records the mappings.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Service is the People step; it answers imports.Mapping for the run.
type Service struct {
	store    Store
	accounts Accounts
	audit    Audit
}

var _ imports.Mapping = (*Service)(nil)

// New returns the step on its ports.
func New(store Store, accounts Accounts, a Audit) *Service {
	return &Service{store: store, accounts: accounts, audit: a}
}

// maxMappings bounds one mapping; peopleList names the list its cursors
// are for.
const (
	maxMappings = 1000
	peopleList  = "importPeople"
)

// Keep implements imports.Mapping: each person with a suggestion (suggest),
// from one read of the accounts and one of the run's claims on them.
func (s *Service) Keep(ctx context.Context, runID uuid.UUID, arrivals []imports.Arrival) error {
	if len(arrivals) == 0 {
		return nil
	}
	targets, err := s.accounts.ImportTargets(ctx)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	usernames := make([]string, len(arrivals))
	for i, a := range arrivals {
		usernames[i] = a.Username
		if c := candidate(a, targets).claim(); c != (uuid.UUID{}) {
			ids = append(ids, c)
		}
	}
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		claimed, err := tx.Claimed(ctx, runID, ids, usernames)
		if err != nil {
			return err
		}
		people, contested := suggest(arrivals, targets, claimed)
		if len(contested) > 0 {
			if err := tx.Unclaim(ctx, runID, contested); err != nil {
				return err
			}
		}
		return tx.AddPeople(ctx, runID, people)
	})
}

// Forget implements imports.Mapping.
func (s *Service) Forget(ctx context.Context, runID uuid.UUID) error {
	return s.store.DeletePeople(ctx, runID)
}

// People lists a run's people by username, a page after cursor, of a
// team (and those of no team) when team is set, each with the name of the
// account they go to.
func (s *Service) People(ctx context.Context, runID uuid.UUID, team, cursor string, limit int) (module.KeyPage[Person], error) {
	if _, err := imports.Admin(ctx); err != nil {
		return module.KeyPage[Person]{}, err
	}
	after := ""
	if cursor != "" {
		parts, err := chat.DecodeKey(cursor, 2)
		if err != nil || parts[0] != peopleList {
			return module.KeyPage[Person]{}, paging.InvalidCursor(imports.ErrInvalidInput)
		}
		after = parts[1]
	}
	if _, err := s.store.Run(ctx, runID); err != nil {
		return module.KeyPage[Person]{}, err
	}
	limit = paging.Limit(limit)
	people, err := s.store.PeoplePage(ctx, runID, team, after, limit+1)
	if err != nil {
		return module.KeyPage[Person]{}, err
	}
	var ids []uuid.UUID
	for _, p := range people {
		if c := p.claim(); c != (uuid.UUID{}) {
			ids = append(ids, c)
		}
	}
	targets, err := s.accounts.ImportTargetsOf(ctx, ids)
	if err != nil {
		return module.KeyPage[Person]{}, err
	}
	name := func(id uuid.UUID) string {
		if j := slices.IndexFunc(targets, func(u identity.User) bool { return u.ID == id }); j >= 0 {
			return targets[j].DisplayName
		}
		return ""
	}
	for i, p := range people {
		if p.Action == imports.ActionAccount {
			people[i].AccountName = name(p.AccountID)
		}
		if p.Match != nil {
			people[i].Match.AccountName = name(p.Match.AccountID)
		}
	}
	page := module.KeyPage[Person]{Items: people[:min(len(people), limit)]}
	if len(people) > limit {
		page.Next = chat.EncodeKey(peopleList, people[limit-1].Username)
	}
	return page, nil
}

// Map stores an admin's choices for people of a run that is ready, each
// by its row: an account must be a person's who is a member or admin (an
// admin's only so, never as a suggestion), a new account needs an address
// no such account has, and a person an earlier run imported keeps their
// target. The audit log records the mapping and each person sent to an
// existing account, with the import's and the account's ids.
func (s *Service) Map(ctx context.Context, runID uuid.UUID, ms []Mapping) error {
	p, err := imports.Admin(ctx)
	if err != nil {
		return err
	}
	if len(ms) == 0 || len(ms) > maxMappings {
		return fmt.Errorf("%w: items: 1 to %d people", imports.ErrInvalidInput, maxMappings)
	}
	targets, err := s.accounts.ImportTargets(ctx)
	if err != nil {
		return err
	}
	if err := s.store.InTx(ctx, func(ctx context.Context, tx Store) error { return s.mapIn(ctx, tx, runID, ms, targets) }); err != nil {
		return err
	}
	s.audit.Record(ctx, audit.Entry{Action: audit.ImportPeopleMapped, Target: "imports/" + runID.String(), Actor: p.UserID, KeyID: p.KeyID,
		Details: map[string]string{"people": strconv.Itoa(len(ms))}})
	// Each person sent to an existing account is an entry of its own: it
	// gives their messages to that account.
	for _, m := range ms {
		if m.Action == imports.ActionAccount {
			s.audit.Record(ctx, audit.Entry{Action: audit.ImportPersonMapped, Target: "users/" + m.AccountID.String(), Actor: p.UserID, KeyID: p.KeyID,
				Details: map[string]string{"importId": runID.String()}})
		}
	}
	return nil
}

// mapIn checks and stores ms under the run's lock, so no start comes
// between.
func (s *Service) mapIn(ctx context.Context, tx Store, runID uuid.UUID, ms []Mapping, targets []identity.User) error {
	r, err := tx.RunForUpdate(ctx, runID)
	if err != nil {
		return err
	}
	if r.State != imports.StateReady {
		return fmt.Errorf("%w: the import is %s; people are mapped before it starts", imports.ErrConflict, r.State)
	}
	usernames := make([]string, len(ms))
	for i, m := range ms {
		usernames[i] = m.Username
	}
	people, err := tx.PeopleNamed(ctx, runID, usernames)
	if err != nil {
		return err
	}
	var errs []error
	for i, m := range ms {
		errs = append(errs, mappable(people, targets, i, m))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if err := tx.MapPeople(ctx, runID, ms); err != nil {
		return err
	}
	return tx.Updated(ctx, runID)
}

// mappable checks the i-th mapping m against the run's people and the
// accounts people may go to.
func mappable(people map[string]Person, targets []identity.User, i int, m Mapping) error {
	field := fmt.Sprintf("items[%d]", i)
	person, ok := people[m.Username]
	switch {
	case !ok:
		return fmt.Errorf("%w: %s.username: not a person of the archive", imports.ErrInvalidInput, field)
	case person.Kept && m.Choice != person.Choice:
		return fmt.Errorf("%w: %s: an earlier import brought %s; where they went stays", imports.ErrConflict, field, m.Username)
	case m.Action != imports.ActionAccount && m.AccountID != (uuid.UUID{}):
		return fmt.Errorf("%w: %s.accountId: only for an account", imports.ErrInvalidInput, field)
	}
	switch m.Action {
	case imports.ActionAccount:
		if !target(targets, m.AccountID) {
			return fmt.Errorf("%w: %s.accountId: not the account of a person who is a member or admin", imports.ErrInvalidInput, field)
		}
	case imports.ActionNew:
		addr, err := identity.NormalizeEmail(person.Email)
		if err != nil {
			return fmt.Errorf("%w: %s: no account can have the address; map or skip them", imports.ErrInvalidInput, field)
		}
		if slices.ContainsFunc(targets, func(u identity.User) bool { return u.Email == addr }) {
			return fmt.Errorf("%w: %s: an account has the address; map them to it or skip them", imports.ErrInvalidInput, field)
		}
	case imports.ActionSkip:
	default:
		return fmt.Errorf("%w: %s.action: account, new or skip", imports.ErrInvalidInput, field)
	}
	return nil
}
