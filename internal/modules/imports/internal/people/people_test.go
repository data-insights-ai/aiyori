// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

var (
	grace = identity.User{ID: uuid.NewV7(), Email: "grace@example.org", DisplayName: "Grace Hopper", Role: identity.RoleMember}
	boss  = identity.User{ID: uuid.NewV7(), Email: "boss@example.org", DisplayName: "The Boss", Role: identity.RoleAdmin}
	gone  = identity.User{ID: uuid.NewV7(), Email: "gone@example.org", DisplayName: "Gone", Role: identity.RoleMember, Disabled: true}
	twins = []identity.User{{ID: uuid.NewV7(), DisplayName: "Sam"}, {ID: uuid.NewV7(), DisplayName: "sam"}}
)

func targets() []identity.User { return append([]identity.User{grace, boss, gone}, twins...) }

func hint(u identity.User, by MatchBy) *Match { return &Match{AccountID: u.ID, By: by} }

// Only an address preselects an account, and never an admin's or a
// disabled one; a name
// is a hint that leaves a new account; what an earlier run recorded is
// kept.
func TestOnlyAnAddressPreselectsAnAccount(t *testing.T) {
	removed := uuid.NewV7()
	newAccount, skip := imports.Choice{Action: imports.ActionNew}, imports.Choice{Action: imports.ActionSkip}
	for name, c := range map[string]struct {
		in    imports.Arrival
		want  imports.Choice
		match *Match
		kept  bool
	}{
		"by address":            {imports.Arrival{Email: "GRACE@example.org"}, account(grace.ID), nil, false},
		"an admin's address":    {imports.Arrival{Email: "boss@example.org"}, skip, hint(boss, MatchAddress), false},
		"a disabled address":    {imports.Arrival{Email: "gone@example.org"}, skip, hint(gone, MatchAddress), false},
		"by name":               {imports.Arrival{Email: "g@old.example.org", DisplayName: " grace hopper "}, newAccount, hint(grace, MatchName), false},
		"an admin's name":       {imports.Arrival{Email: "b@old.example.org", DisplayName: "The Boss"}, newAccount, hint(boss, MatchName), false},
		"by username":           {imports.Arrival{Username: "Grace Hopper", Email: "g@old.example.org"}, newAccount, hint(grace, MatchName), false},
		"two of the name":       {imports.Arrival{Email: "sam@example.org", DisplayName: "Sam"}, newAccount, nil, false},
		"no address":            {imports.Arrival{Email: "nope", DisplayName: "Grace Hopper"}, skip, nil, false},
		"recorded":              {imports.Arrival{Email: "other@example.org", Recorded: grace.ID}, account(grace.ID), nil, true},
		"recorded, now removed": {imports.Arrival{Email: "grace@example.org", Recorded: removed}, skip, nil, true},
	} {
		got := candidate(c.in, targets())
		if got.Choice != c.want || got.Kept != c.kept || !got.Suggested || !sameMatch(got.Match, c.match) {
			t.Errorf("%s: %+v (match %+v), want %+v (match %+v)", name, got, got.Match, c.want, c.match)
		}
	}
}

func sameMatch(a, b *Match) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// No account is preselected or hinted for two people: two of a batch
// claiming it get none, nor does one arriving after another of the run
// claimed it, whose claim goes too; a kept person keeps theirs.
func TestAnAccountIsClaimedByOnePersonAtMost(t *testing.T) {
	two := []imports.Arrival{
		{Username: "g1", Email: "grace@example.org"},
		{Username: "g2", Email: "g@old.example.org", DisplayName: "Grace Hopper"},
	}
	people, contested := suggest(two, targets(), nil)
	if people[0].Action != imports.ActionSkip || people[1].Action != imports.ActionNew || people[1].Match != nil || len(contested) != 0 {
		t.Errorf("two in a batch: %+v, contested %v", people, contested)
	}
	later := []imports.Arrival{{Username: "g3", Email: "g@other.example.org", DisplayName: "Grace Hopper"}}
	people, contested = suggest(later, targets(), map[uuid.UUID]bool{grace.ID: false})
	if people[0].Match != nil || len(contested) != 1 || contested[0] != grace.ID {
		t.Errorf("after an earlier claim: %+v, contested %v", people, contested)
	}
	people, contested = suggest(later, targets(), map[uuid.UUID]bool{grace.ID: true})
	if people[0].Match != nil || len(contested) != 0 {
		t.Errorf("after a kept person: %+v, contested %v", people, contested)
	}
	kept := []imports.Arrival{{Username: "k", Recorded: grace.ID}, {Username: "g", Email: "grace@example.org"}}
	people, _ = suggest(kept, targets(), nil)
	if people[0].Choice != account(grace.ID) || people[1].Action != imports.ActionSkip {
		t.Errorf("beside a kept person: %+v", people)
	}
}
