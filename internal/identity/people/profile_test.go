// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

func TestAPersonChangesTheirProfileAndOthersSeeIt(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	visible := true
	got, err := h.People.UpdateProfile(h.As(bob.Token), people.ProfileChange{
		DisplayName: new("  Bob Builder "), Title: new("Site lead"), Pronouns: new("he/him"),
		TimeZone: new("Europe/Vienna"), Phone: new("+43 1 234-56"), EmailVisible: &visible,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.DisplayName != "Bob Builder" || got.Title != "Site lead" || got.TimeZone != "Europe/Vienna" || got.Email == "" {
		t.Errorf("own profile %+v", got)
	}
	seen, err := h.People.Profile(h.As(ada.Token), bob.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if seen.Pronouns != "he/him" || seen.Phone != "+43 1 234-56" || seen.Email == "" || seen.Handle != nil {
		t.Errorf("seen by ada %+v", seen)
	}
	events := changes(h)
	if len(events) != 1 || events[0].Type != identity.ProfileUpdated || events[0].Topic != identity.DirectoryTopic || events[0].UserID != bob.User.ID {
		t.Errorf("events %+v", events)
	}
	entries, err := h.People.Directory(h.As(ada.Token))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.ID == bob.User.ID && (e.DisplayName != "Bob Builder" || e.Title != "Site lead" || e.Email != "" || e.Phone != "") {
			t.Errorf("directory entry %+v", e)
		}
	}
	found, err := h.People.SearchDirectory(h.As(ada.Token), "builder", 0)
	if err != nil || len(found) != 1 || found[0].Title != "Site lead" || found[0].Email != "" {
		t.Errorf("search %+v, %v", found, err)
	}
}

func TestTheAddressStaysHiddenUnlessShown(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	seen, err := h.People.Profile(h.As(ada.Token), bob.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if seen.Email != "" {
		t.Errorf("address %q shown without consent", seen.Email)
	}
	own, err := h.People.Profile(h.As(bob.Token), bob.User.ID)
	if err != nil || own.Email == "" {
		t.Errorf("own address missing: %+v, %v", own, err)
	}
}

// Hidden is not cleared: the person's own times, and an assistant's for
// them, still follow the zone.
func TestAHiddenTimeZoneIsShownToNobodyElse(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	own, err := h.People.UpdateProfile(h.As(bob.Token), people.ProfileChange{TimeZone: new("Europe/Vienna"), TimeZoneHidden: new(true)})
	if err != nil || own.TimeZone != "Europe/Vienna" || !own.TimeZoneHidden {
		t.Fatalf("own profile %+v, %v", own, err)
	}
	seen, err := h.People.Profile(h.As(ada.Token), bob.User.ID)
	if err != nil || seen.TimeZone != "" {
		t.Errorf("seen by ada: %q, %v", seen.TimeZone, err)
	}
	entries, err := h.People.Directory(h.As(ada.Token))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(entries, func(p identity.Person) bool { return p.ID == bob.User.ID })
	if i < 0 || entries[i].TimeZone != "Europe/Vienna" {
		t.Errorf("the server's own reading: entry %d of %+v", i, entries)
	}
	if _, err := h.People.UpdateProfile(h.As(bob.Token), people.ProfileChange{TimeZoneHidden: new(false)}); err != nil {
		t.Fatal(err)
	}
	seen, err = h.People.Profile(h.As(ada.Token), bob.User.ID)
	if err != nil || seen.TimeZone != "Europe/Vienna" {
		t.Errorf("shown again: %q, %v", seen.TimeZone, err)
	}
}

func TestAProfileChangeIsChecked(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	for name, c := range map[string]people.ProfileChange{
		"time zone":    {TimeZone: new("Mars/Olympus")},
		"local zone":   {TimeZone: new("Local")},
		"long title":   {Title: new(strings.Repeat("x", 101))},
		"control":      {Pronouns: new("she\nher")},
		"phone":        {Phone: new("call me")},
		"empty name":   {DisplayName: new("  ")},
		"long pronoun": {Pronouns: new(strings.Repeat("y", 41))},
	} {
		if _, err := h.People.UpdateProfile(h.As(bob.Token), c); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(changes(h)) != 0 {
		t.Error("a refused change was announced")
	}
	cleared, err := h.People.UpdateProfile(h.As(bob.Token), people.ProfileChange{TimeZone: new(""), Title: new("")})
	if err != nil || cleared.TimeZone != "" {
		t.Errorf("clearing: %+v, %v", cleared, err)
	}
}

func TestADisabledAccountHasNoProfileAndOthersHearOfIt(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	if _, err := h.Accounts.DisableUser(h.As(ada.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.People.Profile(h.As(ada.Token), bob.User.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("profile of a disabled account: %v", err)
	}
	if names, err := h.People.Names(h.As(ada.Token)); err != nil || !slices.Contains(names, bob.User.DisplayName) {
		t.Errorf("the names, a disabled account's too: %v, %v", names, err)
	}
	if !announced(h.Store.Events(), bob.User.ID) {
		t.Error("disabling was not announced")
	}
	before := len(h.Store.Events())
	if _, err := h.Accounts.EnableUser(h.As(ada.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if !announced(h.Store.Events()[before:], bob.User.ID) {
		t.Error("enabling was not announced")
	}
}

// announced says whether a profile.updated for userID went to the directory.
func announced(events []identity.Event, userID uuid.UUID) bool {
	return slices.ContainsFunc(events, func(e identity.Event) bool {
		return e.Type == identity.ProfileUpdated && e.Topic == identity.DirectoryTopic && e.UserID == userID
	})
}

func TestAPersonsOwnNameRefusesHiddenCharacters(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	got, err := h.People.UpdateProfile(h.As(bob.Token), people.ProfileChange{DisplayName: new("می\u200cخواهم"), Title: new("Dev 👨\u200d💻")})
	if err != nil || got.Title != "Dev 👨\u200d💻" {
		t.Fatalf("joiners between letters: %+v, %v", got, err)
	}
	before := len(changes(h))
	if _, err := h.People.UpdateProfile(h.As(bob.Token), people.ProfileChange{DisplayName: new("Bob\u200b")}); !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("a zero-width space: %v", err)
	}
	if events := changes(h)[before:]; len(events) != 0 {
		t.Errorf("announced %+v", events)
	}
}

func TestAnAdminChangesAPersonsNameAndTitle(t *testing.T) {
	log := &audittest.Recorder{}
	h := newHarness(t, identity.WithAudit(log))
	ada := h.Admin()
	bob := h.Member()
	rename := func(name string) people.AdminChange { return people.AdminChange{DisplayName: &name} }
	if _, err := h.People.UpdatePerson(h.As(bob.Token), ada.User.ID, rename("Boss")); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("a member renames another: %v", err)
	}
	for name, change := range map[string]people.AdminChange{
		"nothing":           {},
		"an empty name":     rename("   "),
		"a long name":       rename(strings.Repeat("x", 101)),
		"a long title":      {Title: new(strings.Repeat("x", 101))},
		"a hidden title":    {Title: new("Lead\u202e")},
		"a trailing joiner": {Title: new("Lead\u200d")},
	} {
		if _, err := h.People.UpdatePerson(h.As(ada.Token), bob.User.ID, change); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	bot := h.account(identity.KindService, "Deploy bot", "")
	if _, err := h.People.UpdatePerson(h.As(ada.Token), bot.ID, rename("Robot")); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("a service account renamed: %v", err)
	}
	if events := changes(h); len(events) != 0 {
		t.Fatalf("a refused change was announced: %+v", events)
	}
	got, err := h.People.UpdatePerson(h.As(ada.Token), bob.User.ID, people.AdminChange{DisplayName: new(" Bob Builder "), Title: new(" Site lead ")})
	if err != nil || got.DisplayName != "Bob Builder" || got.Title != "Site lead" {
		t.Fatalf("change: %+v, %v", got, err)
	}
	if own, err := h.People.Profile(h.As(bob.Token), bob.User.ID); err != nil || own.DisplayName != "Bob Builder" || own.Title != "Site lead" {
		t.Errorf("bob's own profile: %+v, %v", own, err)
	}
	events := changes(h)
	if len(events) != 1 || events[0].Type != identity.ProfileUpdated || events[0].Topic != identity.DirectoryTopic || events[0].UserID != bob.User.ID {
		t.Errorf("events %+v", events)
	}
	if e := log.Last(t); e.Action != audit.UserProfileChanged || e.Target != "users/"+bob.User.ID.String() || e.Actor != ada.User.ID ||
		e.Details["fields"] != "displayName,title" || len(e.Details) != 1 {
		t.Errorf("audit %+v", e)
	}
	before, entries := len(h.Store.Events()), len(log.Entries())
	got, err = h.People.UpdatePerson(h.As(ada.Token), bob.User.ID, people.AdminChange{DisplayName: new("Bob Builder "), Title: new("Site lead")})
	if err != nil || got.DisplayName != "Bob Builder" {
		t.Fatalf("no change: %+v, %v", got, err)
	}
	if len(h.Store.Events()) != before || len(log.Entries()) != entries {
		t.Errorf("a change of nothing was written: %+v", h.Store.Events()[before:])
	}
	if _, err := h.People.UpdatePerson(h.As(ada.Token), bob.User.ID, people.AdminChange{DisplayName: new("Bob Builder"), Title: new("")}); err != nil {
		t.Fatal(err)
	}
	if e := log.Last(t); e.Details["fields"] != "title" {
		t.Errorf("audit of a cleared title %+v", e)
	}
}

func TestAnAdminCannotChangeADisabledAccount(t *testing.T) {
	log := &audittest.Recorder{}
	h := newHarness(t, identity.WithAudit(log))
	ada := h.Admin()
	bob := h.Member()
	if _, err := h.Accounts.DisableUser(h.As(ada.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	before, entries := len(h.Store.Events()), len(log.Entries())
	if _, err := h.People.UpdatePerson(h.As(ada.Token), bob.User.ID, people.AdminChange{Title: new("Boss")}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("a disabled account: %v", err)
	}
	if len(h.Store.Events()) != before || len(log.Entries()) != entries {
		t.Error("a refused change was written")
	}
	if p, err := h.Store.ProfileOf(t.Context(), bob.User.ID); err == nil && p.Title != "" {
		t.Errorf("stored title %q", p.Title)
	}
}

// A name stored before the stricter check comes back unchanged with every
// save of the profile form; it is no change, so the rest is saved.
func TestANameStoredBeforeTheCheckDoesNotStopSaving(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	const old = "Bob\u202e"
	if err := h.Store.SetDisplayName(t.Context(), bob.User.ID, old); err != nil {
		t.Fatal(err)
	}
	got, err := h.People.UpdateProfile(h.As(bob.Token), people.ProfileChange{DisplayName: new(old), Pronouns: new("he/him")})
	if err != nil || got.Pronouns != "he/him" || got.DisplayName != old {
		t.Fatalf("own profile: %+v, %v", got, err)
	}
	got, err = h.People.UpdatePerson(h.As(ada.Token), bob.User.ID, people.AdminChange{DisplayName: new(old), Title: new("Site lead")})
	if err != nil || got.Title != "Site lead" {
		t.Fatalf("admin: %+v, %v", got, err)
	}
	if _, err := h.People.UpdateProfile(h.As(bob.Token), people.ProfileChange{DisplayName: new(old + "x")}); !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("a changed name is checked: %v", err)
	}
}
