// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people

import (
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// Person is a person of a run's archive and where they go. Suggested
// says the choice is the analysis's, no admin's; Kept that a run imported
// them, an earlier one of their team or this one, whose target stays. Match is an account
// they may be that only an admin can choose. AccountName is the chosen
// account's display name, filled when a page is listed.
type Person struct {
	Username    string
	Email       string
	DisplayName string
	Teams       []string
	Deactivated bool
	imports.Choice
	Match       *Match
	Suggested   bool
	Kept        bool
	AccountName string
}

// MatchBy is why an account may be a person's.
type MatchBy string

// The hints: the account's name is the person's display name or
// username, or the account has the person's address and is an admin's or
// disabled, which is never chosen for them.
const (
	MatchName    MatchBy = "name"
	MatchAddress MatchBy = "address"
)

// Match is an account a person may be, which no admin chose yet.
type Match struct {
	AccountID   uuid.UUID
	By          MatchBy
	AccountName string
}

// Mapping is an admin's choice for one person.
type Mapping struct {
	Username string
	imports.Choice
}

// candidate is where a person would go on their own: the account an
// earlier run of their team recorded (kept; a removed one as skip); else
// the account of their address, chosen when it is suggestable, else a
// hint that leaves them skipped (a new account cannot have the
// address); else a new account, with the one account of their display
// name or username as a hint; skipped when identity refuses the address.
func candidate(a imports.Arrival, targets []identity.User) Person {
	p := Person{Username: a.Username, Email: a.Email, DisplayName: a.DisplayName, Teams: a.Teams, Deactivated: a.Deactivated, Suggested: true}
	if a.Recorded != (uuid.UUID{}) {
		p.Kept, p.Choice = true, imports.Choice{Action: imports.ActionSkip}
		if target(targets, a.Recorded) {
			p.Choice = account(a.Recorded)
		}
		return p
	}
	addr, err := identity.NormalizeEmail(a.Email)
	if err != nil {
		p.Action = imports.ActionSkip
		return p
	}
	if i := slices.IndexFunc(targets, func(u identity.User) bool { return u.Email == addr }); i >= 0 {
		if !suggestable(targets[i]) {
			p.Action, p.Match = imports.ActionSkip, &Match{AccountID: targets[i].ID, By: MatchAddress}
			return p
		}
		p.Choice = account(targets[i].ID)
		return p
	}
	p.Action = imports.ActionNew
	var named []uuid.UUID
	for _, u := range targets {
		if sameName(u.DisplayName, a.DisplayName) || sameName(u.DisplayName, a.Username) {
			named = append(named, u.ID)
		}
	}
	if len(named) == 1 {
		p.Match = &Match{AccountID: named[0], By: MatchName}
	}
	return p
}

// claim is the account a person is preselected for, kept on or hinted
// at; zero for none.
func (p Person) claim() uuid.UUID {
	switch {
	case p.Action == imports.ActionAccount:
		return p.AccountID
	case p.Match != nil:
		return p.Match.AccountID
	}
	return uuid.UUID{}
}

// suggest makes each arrival's candidate its suggestion, so that no
// account is preselected or hinted for more than one person: an account
// two people claim, or one a person of the run claims already (claimed;
// true when kept), is claimed by none of the new ones, and contested
// lists the accounts the earlier claims must give up too. Kept people
// keep theirs.
func suggest(arrivals []imports.Arrival, targets []identity.User, claimed map[uuid.UUID]bool) (people []Person, contested []uuid.UUID) {
	people = make([]Person, len(arrivals))
	uses := map[uuid.UUID]int{}
	for i, a := range arrivals {
		people[i] = candidate(a, targets)
		if c := people[i].claim(); c != (uuid.UUID{}) {
			uses[c]++
		}
	}
	for i, p := range people {
		c := p.claim()
		_, earlier := claimed[c]
		if p.Kept || c == (uuid.UUID{}) || uses[c] < 2 && !earlier {
			continue
		}
		if p.Action == imports.ActionAccount {
			people[i].Choice = imports.Choice{Action: imports.ActionSkip}
		}
		people[i].Match = nil
		if earlier && !claimed[c] && !slices.Contains(contested, c) {
			contested = append(contested, c)
		}
	}
	return people, contested
}

func account(id uuid.UUID) imports.Choice {
	return imports.Choice{Action: imports.ActionAccount, AccountID: id}
}

func target(targets []identity.User, id uuid.UUID) bool {
	return slices.ContainsFunc(targets, func(u identity.User) bool { return u.ID == id })
}

func sameName(a, b string) bool {
	return b != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
