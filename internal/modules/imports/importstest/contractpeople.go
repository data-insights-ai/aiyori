// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importstest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
)

// PeopleContract is what every people.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store and
// the imports.Store on the same data, which holds the runs and erases
// accounts.
func PeopleContract(t *testing.T, open func(t *testing.T) (imports.Store, people.Store)) {
	t.Run("people stored once each as suggestions, paged by username and team", func(t *testing.T) { s, p := open(t); added(t, s, p) })
	t.Run("claims, and giving them up", func(t *testing.T) { s, p := open(t); claims(t, s, p) })
	t.Run("withdrawn suggestions, kept people and admins' choices", func(t *testing.T) { s, p := open(t); choices(t, s, p) })
	t.Run("people go with their run, their account and their transaction", func(t *testing.T) { s, p := open(t); gone(t, s, p) })
}

// person is a person of team preselected for account, or for none when
// it is zero.
func person(name, team string, account uuid.UUID) people.Person {
	p := people.Person{Username: name, Email: name + "@example.org", DisplayName: "Display " + name, Action: imports.ActionNew}
	if team != "" {
		p.Teams = []string{team}
	}
	if account != (uuid.UUID{}) {
		p.Choice = imports.Choice{Action: imports.ActionAccount, AccountID: account}
	}
	return p
}

// started is a run of s with ps.
func started(t *testing.T, s imports.Store, p people.Store, ps ...people.Person) uuid.UUID {
	t.Helper()
	r := newRun(imports.StateReady, false)
	insert(t, s, r)
	if err := p.AddPeople(t.Context(), r.ID, ps); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func named(t *testing.T, p people.Store, runID uuid.UUID, names ...string) map[string]people.Person {
	t.Helper()
	got, err := p.PeopleNamed(t.Context(), runID, names)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func usernames(ps []people.Person) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Username
	}
	return out
}

func added(t *testing.T, s imports.Store, p people.Store) {
	ctx := t.Context()
	ada, hinted := uuid.NewV7(), uuid.NewV7()
	bob := person("bob", "acme", uuid.UUID{})
	bob.Teams, bob.Deactivated, bob.Suggested, bob.Kept, bob.AccountName = []string{"acme", "other"}, true, false, true, "Bob's account"
	bob.Match = &people.Match{AccountID: hinted, By: people.MatchName, AccountName: "Hinted"}
	runID := started(t, s, p, person("ada", "acme", ada), bob, person("cy", "", uuid.UUID{}), person("dan", "other", uuid.UUID{}))
	changed := person("ada", "other", uuid.NewV7())
	if err := p.AddPeople(ctx, runID, []people.Person{changed}); err != nil {
		t.Fatal(err)
	}
	got := named(t, p, runID, "ada", "bob", "nobody")
	if a := got["ada"]; len(got) != 2 || a.Email != "ada@example.org" || a.DisplayName != "Display ada" || !slices.Equal(a.Teams, []string{"acme"}) ||
		a.Choice != (imports.Choice{Action: imports.ActionAccount, AccountID: ada}) || !a.Suggested || a.Kept || a.Match != nil {
		t.Errorf("ada, stored once: %+v", got)
	}
	if b := got["bob"]; !b.Deactivated || !b.Suggested || !b.Kept || b.AccountName != "" || b.Match == nil ||
		*b.Match != (people.Match{AccountID: hinted, By: people.MatchName}) || b.Choice != (imports.Choice{Action: imports.ActionNew}) {
		t.Errorf("bob, a suggestion with his hint, without the accounts' names: %+v", got["bob"])
	}
	page := func(team, after string, limit int, want ...string) {
		t.Helper()
		if got, err := p.PeoplePage(ctx, runID, team, after, limit); err != nil || !slices.Equal(usernames(got), want) {
			t.Errorf("the page of %q after %q: %v, %v; want %v", team, after, usernames(got), err, want)
		}
	}
	page("", "", 10, "ada", "bob", "cy", "dan")
	page("acme", "", 10, "ada", "bob", "cy")
	page("acme", "ada", 1, "bob")
	page("other", "bob", 10, "cy", "dan")
	if err := p.AddPeople(ctx, uuid.NewV7(), []people.Person{changed}); err == nil {
		t.Error("people of an unknown run were stored")
	}
}

func claims(t *testing.T, s imports.Store, p people.Store) {
	ctx := t.Context()
	ada, kept, hinted, cy := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	eve, bob := person("eve", "", kept), person("bob", "", uuid.UUID{})
	eve.Kept, bob.Match = true, &people.Match{AccountID: hinted, By: people.MatchName}
	runID := started(t, s, p, person("ada", "", ada), bob, eve, person("cy", "", cy), person("ann", "", cy))
	if err := p.MapPeople(ctx, runID, []people.Mapping{{Username: "ann", Action: imports.ActionAccount, AccountID: cy}}); err != nil {
		t.Fatal(err)
	}
	other := started(t, s, p, person("zed", "", ada))
	claimed, err := p.Claimed(ctx, runID, []uuid.UUID{ada, kept, hinted, cy, uuid.NewV7()}, []string{"ada"})
	if err != nil || len(claimed) != 3 || !claimed[kept] || claimed[hinted] || claimed[cy] {
		t.Errorf("claimed but by ada: %v, %v", claimed, err)
	}
	if claimed, _ := p.Claimed(ctx, runID, []uuid.UUID{ada}, []string{}); len(claimed) != 1 || claimed[ada] {
		t.Errorf("claimed by anyone: %v", claimed)
	}
	if err := p.Unclaim(ctx, runID, []uuid.UUID{cy, kept, hinted, ada}); err != nil {
		t.Fatal(err)
	}
	got := named(t, p, runID, "ada", "bob", "eve", "cy", "ann")
	skip := imports.Choice{Action: imports.ActionSkip}
	if got["ada"].Choice != skip || got["cy"].Choice != skip || got["bob"].Match != nil || got["bob"].Action != imports.ActionNew {
		t.Errorf("suggestions given up: %+v", got)
	}
	if got["eve"].AccountID != kept || got["ann"].AccountID != cy {
		t.Errorf("a kept person and an admin's choice stay: %+v", got)
	}
	if z := named(t, p, other, "zed")["zed"]; z.AccountID != ada {
		t.Errorf("another run's person: %+v", z)
	}
}

func choices(t *testing.T, s imports.Store, p people.Store) {
	ctx := t.Context()
	ada, dan, eve, fay := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	kept := person("eve", "", eve)
	kept.Kept = true
	runID := started(t, s, p, person("ada", "", ada), person("dan", "", dan), person("dee", "", dan), kept, person("fay", "", fay), person("gus", "", uuid.UUID{}))
	err := p.MapPeople(ctx, runID, []people.Mapping{
		{Username: "fay", Action: imports.ActionAccount, AccountID: fay},
		{Username: "gus", Action: imports.ActionSkip},
		{Username: "eve", Action: imports.ActionNew},
		{Username: "nobody", Action: imports.ActionNew},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := named(t, p, runID, "fay", "gus", "eve")
	if got["fay"].Suggested || got["gus"].Suggested || got["gus"].Action != imports.ActionSkip || got["eve"].AccountID != eve || !got["eve"].Suggested {
		t.Errorf("admins' choices, a kept person staying: %+v", got)
	}
	ids, err := p.SuggestedAccounts(ctx, runID)
	slices.SortFunc(ids, uuid.UUID.Compare)
	if err != nil || !slices.Equal(ids, slices.SortedFunc(slices.Values([]uuid.UUID{ada, dan}), uuid.UUID.Compare)) {
		t.Errorf("suggested, once each: %v, %v", ids, err)
	}
	if n, err := p.Withdraw(ctx, runID, []uuid.UUID{dan, ada, fay, eve}, []uuid.UUID{dan}); err != nil || n != 3 {
		t.Errorf("withdrew %d, %v; want ada, dan and dee", n, err)
	}
	got = named(t, p, runID, "ada", "dan", "fay")
	d := got["dan"]
	if d.Choice != (imports.Choice{Action: imports.ActionSkip}) || d.Match == nil || *d.Match != (people.Match{AccountID: dan, By: people.MatchAddress}) {
		t.Errorf("dan, skipped with his account as a hint: %+v", d)
	}
	if a := got["ada"]; a.Action != imports.ActionSkip || a.Match != nil || got["fay"].AccountID != fay {
		t.Errorf("ada skipped without a hint, fay as an admin chose: %+v", got)
	}
	if err := errors.Join(p.KeepPerson(ctx, runID, "dan"), p.KeepPerson(ctx, runID, "nobody")); err != nil {
		t.Fatal(err)
	}
	if d := named(t, p, runID, "dan")["dan"]; !d.Kept {
		t.Errorf("a person the run imported is kept: %+v", d)
	}
}

func gone(t *testing.T, s imports.Store, p people.Store) {
	ctx := t.Context()
	ada, hinted := uuid.NewV7(), uuid.NewV7()
	bob := person("bob", "", uuid.UUID{})
	bob.Match = &people.Match{AccountID: hinted, By: people.MatchName}
	runID := started(t, s, p, person("ada", "", ada), bob)
	other := started(t, s, p, person("ada", "", ada), person("cy", "", uuid.UUID{}))
	if err := errors.Join(s.ForgetTarget(ctx, ada), s.ForgetTarget(ctx, hinted)); err != nil {
		t.Fatal(err)
	}
	if got := named(t, p, runID, "ada", "bob"); len(got) != 1 || got["bob"].Match != nil {
		t.Errorf("after the accounts' erasure: %+v", got)
	}
	if err := p.DeletePeople(ctx, runID); err != nil {
		t.Fatal(err)
	}
	if got := named(t, p, runID, "bob"); len(got) != 0 {
		t.Errorf("the people of a run that ended: %+v", got)
	}
	if err := s.DeleteRun(ctx, other); err != nil {
		t.Fatal(err)
	}
	if got := named(t, p, other, "cy"); len(got) != 0 {
		t.Errorf("the people of a deleted run: %+v", got)
	}
	boom := errors.New("boom")
	err := p.InTx(ctx, func(ctx context.Context, tx people.Store) error {
		if err := tx.AddPeople(ctx, runID, []people.Person{person("lost", "", uuid.UUID{})}); err != nil {
			return err
		}
		return boom
	})
	if got := named(t, p, runID, "lost"); !errors.Is(err, boom) || len(got) != 0 {
		t.Errorf("a failed transaction kept %+v: %v", got, err)
	}
}
