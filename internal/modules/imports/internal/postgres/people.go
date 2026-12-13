// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/postgres/gen"
)

// People is the store as the People step sees it, on the same tables and
// transactions.
type People struct{ *Store }

var _ people.Store = People{}

// People returns the store of the People step.
func (s *Store) People() People { return People{s} }

// InTx implements people.Store.
func (p People) InTx(ctx context.Context, fn func(context.Context, people.Store) error) error {
	return p.Store.InTx(ctx, func(ctx context.Context, tx imports.Store) error { return fn(ctx, People{tx.(*Store)}) })
}

// personRow is a person as AddPeople and MapPeople read them from JSON.
type personRow struct {
	Username    string     `json:"username"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	Teams       []string   `json:"teams"`
	Deactivated bool       `json:"deactivated"`
	Action      string     `json:"action"`
	AccountID   *uuid.UUID `json:"account_id"`
	MatchID     *uuid.UUID `json:"match_account_id"`
	MatchBy     *string    `json:"match_by"`
	Kept        bool       `json:"kept"`
}

func accountOf(c imports.Choice) *uuid.UUID {
	if c.Action != imports.ActionAccount {
		return nil
	}
	return &c.AccountID
}

// AddPeople implements people.Store, in one statement.
func (p People) AddPeople(ctx context.Context, runID uuid.UUID, ps []people.Person) error {
	rows := make([]personRow, len(ps))
	for i, x := range ps {
		rows[i] = personRow{Username: x.Username, Email: x.Email, DisplayName: x.DisplayName, Teams: append([]string{}, x.Teams...),
			Deactivated: x.Deactivated, Action: string(x.Action), AccountID: accountOf(x.Choice), Kept: x.Kept}
		if x.Match != nil {
			by := string(x.Match.By)
			rows[i].MatchID, rows[i].MatchBy = &x.Match.AccountID, &by
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("encode people: %w", err)
	}
	return p.q(ctx).AddPeople(ctx, gen.AddPeopleParams{RunID: runID, People: raw})
}

// PeoplePage implements people.Store.
func (p People) PeoplePage(ctx context.Context, runID uuid.UUID, team, after string, limit int) ([]people.Person, error) {
	page := gen.PeoplePageParams{RunID: runID, Team: team, After: after, Limit: safecast.IntToInt32(limit)}
	rows, err := p.q(ctx).PeoplePage(ctx, page)
	if err != nil {
		return nil, err
	}
	out := make([]people.Person, len(rows))
	for i, r := range rows {
		out[i] = toPerson(r)
	}
	return out, nil
}

// PeopleNamed implements people.Store.
func (p People) PeopleNamed(ctx context.Context, runID uuid.UUID, usernames []string) (map[string]people.Person, error) {
	rows, err := p.q(ctx).PeopleNamed(ctx, gen.PeopleNamedParams{RunID: runID, Usernames: usernames})
	if err != nil {
		return nil, err
	}
	out := make(map[string]people.Person, len(rows))
	for _, r := range rows {
		out[r.Username] = toPerson(r)
	}
	return out, nil
}

// MapPeople implements people.Store, in one statement.
func (p People) MapPeople(ctx context.Context, runID uuid.UUID, ms []people.Mapping) error {
	rows := make([]personRow, len(ms))
	for i, m := range ms {
		rows[i] = personRow{Username: m.Username, Action: string(m.Action), AccountID: accountOf(m.Choice)}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("encode mappings: %w", err)
	}
	return p.q(ctx).MapPeople(ctx, gen.MapPeopleParams{RunID: runID, Mappings: raw})
}

// Claimed implements people.Store.
func (p People) Claimed(ctx context.Context, runID uuid.UUID, ids []uuid.UUID, except []string) (map[uuid.UUID]bool, error) {
	rows, err := p.q(ctx).Claimed(ctx, gen.ClaimedParams{RunID: runID, Ids: ids, OthersThan: except})
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	for _, r := range rows {
		if r.ID != nil {
			out[*r.ID] = out[*r.ID] || r.Kept
		}
	}
	return out, nil
}

// Unclaim implements people.Store.
func (p People) Unclaim(ctx context.Context, runID uuid.UUID, ids []uuid.UUID) error {
	return p.q(ctx).Unclaim(ctx, gen.UnclaimParams{RunID: runID, Ids: ids})
}

// SuggestedAccounts implements people.Store.
func (p People) SuggestedAccounts(ctx context.Context, runID uuid.UUID) ([]uuid.UUID, error) {
	return p.q(ctx).SuggestedAccounts(ctx, runID)
}

// Withdraw implements people.Store.
func (p People) Withdraw(ctx context.Context, runID uuid.UUID, ids, hinted []uuid.UUID) (int, error) {
	n, err := p.q(ctx).Withdraw(ctx, gen.WithdrawParams{RunID: runID, Ids: ids, Hinted: append([]uuid.UUID{}, hinted...)})
	return int(n), err
}

// KeepPerson implements people.Store.
func (p People) KeepPerson(ctx context.Context, runID uuid.UUID, username string) error {
	return p.q(ctx).KeepPerson(ctx, gen.KeepPersonParams{RunID: runID, Username: username})
}

// DeletePeople implements people.Store.
func (p People) DeletePeople(ctx context.Context, runID uuid.UUID) error {
	return p.q(ctx).DeletePeople(ctx, runID)
}

func toPerson(r gen.ImportsPerson) people.Person {
	out := people.Person{Username: r.Username, Email: r.Email, DisplayName: r.DisplayName, Teams: r.Teams, Deactivated: r.Deactivated,
		Action: imports.Action(r.Action), Suggested: r.Suggested, Kept: r.Kept}
	if r.AccountID != nil {
		out.AccountID = *r.AccountID
	}
	if r.MatchAccountID != nil && r.MatchBy != nil {
		out.Match = &people.Match{AccountID: *r.MatchAccountID, By: people.MatchBy(*r.MatchBy)}
	}
	return out
}
