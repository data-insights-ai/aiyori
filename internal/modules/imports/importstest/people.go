// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importstest

import (
	"context"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
)

// People is the store as the People step sees it.
type People struct{ *Store }

var _ people.Store = People{}

// People returns the store of the People step, on the same data.
func (s *Store) People() People { return People{s} }

// InTx implements people.Store.
func (p People) InTx(ctx context.Context, fn func(context.Context, people.Store) error) error {
	return p.Store.InTx(ctx, func(ctx context.Context, tx imports.Store) error { return fn(ctx, People{tx.(*Store)}) })
}

// AddPeople implements people.Store: a person of a run that is there,
// stored as the analysis's suggestion; the accounts' names are not
// stored but read.
func (p People) AddPeople(_ context.Context, runID uuid.UUID, ps []people.Person) error {
	defer p.lock()()
	if _, ok := p.data().runs[runID]; !ok && len(ps) > 0 {
		return errNoRun
	}
	rows := p.data().people[runID]
	if rows == nil {
		rows = map[string]people.Person{}
		p.data().people[runID] = rows
	}
	for _, person := range ps {
		if _, ok := rows[person.Username]; !ok {
			person.Suggested, person.AccountName = true, ""
			if person.Match != nil {
				person.Match = &people.Match{AccountID: person.Match.AccountID, By: person.Match.By}
			}
			rows[person.Username] = person
		}
	}
	return nil
}

// PeoplePage implements people.Store.
func (p People) PeoplePage(_ context.Context, runID uuid.UUID, team, after string, limit int) ([]people.Person, error) {
	defer p.lock()()
	var out []people.Person
	for _, person := range p.data().people[runID] {
		if person.Username > after && (team == "" || len(person.Teams) == 0 || slices.Contains(person.Teams, team)) {
			out = append(out, person)
		}
	}
	slices.SortFunc(out, func(a, b people.Person) int { return strings.Compare(a.Username, b.Username) })
	return out[:min(len(out), limit)], nil
}

// PeopleNamed implements people.Store.
func (p People) PeopleNamed(_ context.Context, runID uuid.UUID, usernames []string) (map[string]people.Person, error) {
	defer p.lock()()
	out := map[string]people.Person{}
	for _, name := range usernames {
		if person, ok := p.data().people[runID][name]; ok {
			out[name] = person
		}
	}
	return out, nil
}

// MapPeople implements people.Store.
func (p People) MapPeople(_ context.Context, runID uuid.UUID, ms []people.Mapping) error {
	defer p.lock()()
	for _, m := range ms {
		if person, ok := p.data().people[runID][m.Username]; ok && !person.Kept {
			person.Choice, person.Suggested = m.Choice, false
			p.data().people[runID][m.Username] = person
		}
	}
	return nil
}

// DeletePeople implements people.Store.
func (p People) DeletePeople(_ context.Context, runID uuid.UUID) error {
	defer p.lock()()
	delete(p.data().people, runID)
	return nil
}

// Claimed implements people.Store.
func (p People) Claimed(_ context.Context, runID uuid.UUID, ids []uuid.UUID, except []string) (map[uuid.UUID]bool, error) {
	defer p.lock()()
	out := map[uuid.UUID]bool{}
	for name, person := range p.data().people[runID] {
		if slices.Contains(except, name) {
			continue
		}
		if person.Action == imports.ActionAccount && slices.Contains(ids, person.AccountID) {
			out[person.AccountID] = out[person.AccountID] || person.Kept
		}
		if person.Match != nil && slices.Contains(ids, person.Match.AccountID) {
			if _, ok := out[person.Match.AccountID]; !ok {
				out[person.Match.AccountID] = false // a hint is never kept
			}
		}
	}
	return out, nil
}

// Unclaim implements people.Store.
func (p People) Unclaim(_ context.Context, runID uuid.UUID, ids []uuid.UUID) error {
	defer p.lock()()
	for name, person := range p.data().people[runID] {
		if !person.Suggested || person.Kept {
			continue
		}
		if person.Action == imports.ActionAccount && slices.Contains(ids, person.AccountID) {
			person.Choice = imports.Choice{Action: imports.ActionSkip}
		}
		if person.Match != nil && slices.Contains(ids, person.Match.AccountID) {
			person.Match = nil
		}
		p.data().people[runID][name] = person
	}
	return nil
}

// withdrawable is a person Withdraw may skip.
func withdrawable(p people.Person) bool {
	return p.Suggested && !p.Kept && p.Action == imports.ActionAccount
}

// SuggestedAccounts implements people.Store.
func (p People) SuggestedAccounts(_ context.Context, runID uuid.UUID) ([]uuid.UUID, error) {
	defer p.lock()()
	var out []uuid.UUID
	for _, person := range p.data().people[runID] {
		if withdrawable(person) && !slices.Contains(out, person.AccountID) {
			out = append(out, person.AccountID)
		}
	}
	return out, nil
}

// Withdraw implements people.Store.
func (p People) Withdraw(_ context.Context, runID uuid.UUID, ids, hinted []uuid.UUID) (int, error) {
	defer p.lock()()
	n := 0
	for name, person := range p.data().people[runID] {
		if !withdrawable(person) || !slices.Contains(ids, person.AccountID) {
			continue
		}
		person.Match = nil
		if slices.Contains(hinted, person.AccountID) {
			person.Match = &people.Match{AccountID: person.AccountID, By: people.MatchAddress}
		}
		person.Choice = imports.Choice{Action: imports.ActionSkip}
		p.data().people[runID][name] = person
		n++
	}
	return n, nil
}

// KeepPerson implements people.Store.
func (p People) KeepPerson(_ context.Context, runID uuid.UUID, username string) error {
	defer p.lock()()
	if person, ok := p.data().people[runID][username]; ok {
		person.Kept = true
		p.data().people[runID][username] = person
	}
	return nil
}
