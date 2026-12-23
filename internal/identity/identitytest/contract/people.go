// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// peopleCases are what a people.Store holds of the directory, profiles
// and preferences.
var peopleCases = cases{
	{"the accounts page goes by name behind a cursor; text, kind and role narrow it", accountsPage},
	{"the directory finds enabled names by word start, addresses whole or by start", directorySearch},
	{"preferences start from the defaults, each field on its own", preferences},
	{"a profile keeps what a change leaves unset; a rename needs the account", profiles},
}

// names are the users' display names.
func names(users []identity.User) []string {
	out := make([]string, 0, len(users))
	for _, u := range users {
		out = append(out, u.DisplayName)
	}
	return out
}

func accountsPage(t *testing.T, s Store) {
	ctx := t.Context()
	for i, name := range []string{"Delta", "Alpha", "Charlie", "Bravo", "Echo_100"} {
		Person(t, s, name, i)
	}
	ada := Must(s.UserByEmail(ctx, "alpha@example.org"))(t)
	assistant(t, s, "Bot", ada.ID, &ada.ID, 9)
	if err := s.SetUserRole(ctx, ada.ID, identity.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	var got []string
	l := people.UserListing{Kinds: []identity.Kind{identity.KindPerson}, Limit: 2}
	for range 5 {
		page := Must(s.ListUsersPage(ctx, l))(t)
		got = append(got, names(page)...)
		if len(page) < 2 {
			break
		}
		last := page[len(page)-1]
		l.After = &people.UserKey{Name: last.DisplayName, ID: last.ID}
	}
	if want := []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo_100"}; !slices.Equal(got, want) {
		t.Errorf("people by name: %v, want %v", got, want)
	}
	for _, c := range []struct {
		l    people.UserListing
		want []string
	}{
		{people.UserListing{Text: "O_1", Limit: 10}, []string{"Echo_100"}},
		{people.UserListing{Text: "CHAR", Limit: 10}, []string{"Charlie"}},
		{people.UserListing{Text: "bravo@", Limit: 10}, []string{"Bravo"}},
		{people.UserListing{Kinds: []identity.Kind{identity.KindAssistant}, Limit: 10}, []string{"Bot"}},
		{people.UserListing{Kinds: []identity.Kind{identity.KindAssistant, identity.KindPerson}, Role: identity.RoleAdmin, Limit: 10}, []string{"Alpha"}},
		{people.UserListing{Role: identity.RoleAdmin, Limit: 10}, []string{"Alpha"}},
		{people.UserListing{Limit: 3}, []string{"Alpha", "Bot", "Bravo"}},
	} {
		if got := names(Must(s.ListUsersPage(ctx, c.l))(t)); !slices.Equal(got, c.want) {
			t.Errorf("listing %+v: %v, want %v", c.l, got, c.want)
		}
	}
}

func directorySearch(t *testing.T, s Store) {
	ctx := t.Context()
	add := func(name, email string) identity.User {
		u := newPerson(name, 1)
		u.Email = email
		return Insert(t, s, u)
	}
	grace := add("Grace Hopper", "grace@example.org")
	add("Hopper Fan", "fan@example.org")
	eve := add("Eve Hopper", "eve@example.org")
	add("Ada_Lovelace", "ada@example.org")
	if err := s.SetUserDisabled(ctx, eve.ID, new(At(2))); err != nil {
		t.Fatal(err)
	}
	member := func(text string) people.Search { return people.Search{Text: text} }
	admin := func(text string) people.Search { return people.Search{Text: text, EmailPrefix: true} }
	for _, c := range []struct {
		search people.Search
		limit  int
		want   []string
	}{
		{member("hop"), 10, []string{"Hopper Fan", "Grace Hopper"}},
		{member("hop"), 1, []string{"Hopper Fan"}},
		{member("grace"), 10, []string{"Grace Hopper"}},
		{member("ada_"), 10, []string{"Ada_Lovelace"}},
		{member("grace@example.org"), 10, []string{"Grace Hopper"}},
		{member("fan@"), 10, nil},
		{admin("fan@"), 10, []string{"Hopper Fan"}},
		{member("a%"), 10, nil},
		{admin("a%"), 10, nil},
		{admin("_"), 10, nil},
		{people.Search{Text: "hop", Only: []uuid.UUID{grace.ID}}, 10, []string{"Grace Hopper"}},
	} {
		if got := names(Must(s.SearchUsers(ctx, c.search, c.limit))(t)); !slices.Equal(got, c.want) {
			t.Errorf("search %+v: %v, want %v", c.search, got, c.want)
		}
	}
}

func preferences(t *testing.T, s Store) {
	ctx := t.Context()
	ada := Person(t, s, "Ada", 1)
	_, err := s.PreferencesOf(ctx, ada.ID)
	NotFound(t, "preferences before any change", err)
	if _, err := s.UpdatePreferences(ctx, ada.ID, people.PreferencesChange{Theme: new("dark")}, At(2)); err != nil {
		t.Fatal(err)
	}
	got := Must(s.UpdatePreferences(ctx, ada.ID, people.PreferencesChange{Language: new("es"), JoinLeave: new(false)}, At(3)))(t)
	want := identity.DefaultPreferences
	want.Theme, want.Language, want.JoinLeave = "dark", "es", false
	if got != want {
		t.Errorf("returned %+v, want %+v", got, want)
	}
	if got := Must(s.PreferencesOf(ctx, ada.ID))(t); got != want {
		t.Errorf("stored %+v, want %+v", got, want)
	}
}

func profiles(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	_, err := s.ProfileOf(ctx, ada.ID)
	NotFound(t, "a profile before any change", err)
	if err := s.ChangeProfile(ctx, ada.ID, people.ProfileChange{Title: new("Founder"), TimeZone: new("Europe/London")}, At(3)); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeProfile(ctx, ada.ID, people.ProfileChange{Pronouns: new("she/her"), EmailVisible: new(true), TimeZoneHidden: new(true)}, At(4)); err != nil {
		t.Fatal(err)
	}
	got := Must(s.ProfileOf(ctx, ada.ID))(t)
	if got.UserID != ada.ID || got.Title != "Founder" || got.TimeZone != "Europe/London" || got.Pronouns != "she/her" ||
		!got.EmailVisible || !got.TimeZoneHidden ||
		got.Phone != "" || !got.UpdatedAt.Equal(At(4)) {
		t.Errorf("profile %+v", got)
	}
	if err := s.ChangeProfile(ctx, ada.ID, people.ProfileChange{Title: new("")}, At(5)); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.ProfileOf(ctx, ada.ID))(t); got.Title != "" || got.Pronouns != "she/her" {
		t.Errorf("a cleared title: %+v", got)
	}
	if got := Must(s.ProfilesOf(ctx, []uuid.UUID{ada.ID, bob.ID, uuid.NewV7()}))(t); len(got) != 1 || got[0].UserID != ada.ID {
		t.Errorf("profiles of those that have one: %+v", got)
	}
	if err := s.SetDisplayName(ctx, ada.ID, "Ada Lovelace"); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.UserByID(ctx, ada.ID))(t); got.DisplayName != "Ada Lovelace" {
		t.Errorf("renamed: %q", got.DisplayName)
	}
	NotFound(t, "an unknown account renamed", s.SetDisplayName(ctx, uuid.NewV7(), "Nobody"))
}

// profileTitle is a change of the title alone.
func profileTitle(title string) people.ProfileChange { return people.ProfileChange{Title: &title} }
