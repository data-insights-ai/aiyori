// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
)

func TestPreferencesStartAsDefaultsAndChangeOneByOne(t *testing.T) {
	h := newHarness(t)
	ada := h.As(h.Admin().Token)

	got, err := h.People.MyPreferences(ada)
	if err != nil || got != identity.DefaultPreferences {
		t.Fatalf("before any change: %+v, %v", got, err)
	}
	if _, err := h.People.UpdateMyPreferences(ada, people.PreferencesChange{Theme: new("dark"), Density: new("spacious")}); err != nil {
		t.Fatal(err)
	}
	got, err = h.People.UpdateMyPreferences(ada, people.PreferencesChange{
		Language: new("de"), SendKey: new("modEnter"), UnreadSection: new(true), JoinLeave: new(false),
	})
	want := identity.Preferences{
		Theme: "dark", Density: "spacious", Language: "de", TimeFormat: "auto", SendKey: "modEnter", LinkPreviews: true, UnreadSection: true,
		PreviewMyLinks: true,
	}
	if err != nil || got != want {
		t.Fatalf("after two changes: %+v, %v; want %+v", got, err, want)
	}
	if again, _ := h.People.MyPreferences(ada); again != want {
		t.Errorf("read back %+v, want %+v", again, want)
	}
	me, _ := identity.PrincipalFrom(ada)
	told := identity.Event{Type: identity.PreferencesChanged, Topic: identity.UserTopic(me.UserID), UserID: me.UserID}
	var changed []identity.Event
	for _, e := range h.Store.Events() {
		if e.Type == identity.PreferencesChanged {
			changed = append(changed, e)
		}
	}
	if len(changed) != 2 || changed[0] != told || changed[1] != told {
		t.Errorf("preference events %+v, want two %+v", changed, told)
	}
}

func TestAPreferenceTakesOnlyItsChoices(t *testing.T) {
	h := newHarness(t)
	ada := h.As(h.Admin().Token)
	for _, change := range []people.PreferencesChange{
		{Theme: new("blue")}, {Density: new("")}, {Language: new("fr")}, {TimeFormat: new("12h")}, {SendKey: new("shiftEnter")},
	} {
		if _, err := h.People.UpdateMyPreferences(ada, change); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%+v: %v, want identity.ErrInvalidInput", change, err)
		}
	}
	if got, _ := h.People.MyPreferences(ada); got != identity.DefaultPreferences {
		t.Errorf("a refused change was kept: %+v", got)
	}
}

func TestPreferencesNeedACaller(t *testing.T) {
	h := newHarness(t)
	if _, err := h.People.MyPreferences(context.Background()); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("read without a caller: %v", err)
	}
	if _, err := h.People.UpdateMyPreferences(context.Background(), people.PreferencesChange{}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("change without a caller: %v", err)
	}
}

func TestARecipientIsAnEnabledPersonInTheirLanguage(t *testing.T) {
	h := newHarness(t)
	signed := h.Admin()
	ada := h.As(signed.Token)
	u, language, err := h.People.Recipient(t.Context(), signed.User.ID)
	if err != nil || u.Email != "admin@example.org" || language != "en" {
		t.Fatalf("before any choice: %+v, %q, %v", u, language, err)
	}
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(ada, settings.Change{DefaultLanguage: new("es")}); err != nil {
		t.Fatal(err)
	}
	if _, language, _ := h.People.Recipient(t.Context(), signed.User.ID); language != "es" {
		t.Errorf("auto follows the workspace: %q", language)
	}
	if _, err := h.People.UpdateMyPreferences(ada, people.PreferencesChange{Language: new("de")}); err != nil {
		t.Fatal(err)
	}
	if _, language, _ := h.People.Recipient(t.Context(), signed.User.ID); language != "de" {
		t.Errorf("their own choice: %q", language)
	}
	if _, _, err := h.People.Recipient(t.Context(), uuid.NewV7()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}

// The previews module reads whether the links a person posts get
// previews, with no caller: on until they turn it off; hiding previews
// for themselves (linkPreviews) changes nothing of it.
func TestLinkPreviewsOfAPersonFollowTheirPreference(t *testing.T) {
	h := newHarness(t)
	ada := h.As(h.Admin().Token)
	me, _ := identity.PrincipalFrom(ada)
	on, err := h.People.LinkPreviewsOf(t.Context(), me.UserID)
	if err != nil || !on {
		t.Fatalf("before any change: %v, %v", on, err)
	}
	if _, err := h.People.UpdateMyPreferences(ada, people.PreferencesChange{LinkPreviews: new(false)}); err != nil {
		t.Fatal(err)
	}
	on, err = h.People.LinkPreviewsOf(t.Context(), me.UserID)
	if err != nil || !on {
		t.Fatalf("hiding previews: %v, %v", on, err)
	}
	if _, err := h.People.UpdateMyPreferences(ada, people.PreferencesChange{PreviewMyLinks: new(false)}); err != nil {
		t.Fatal(err)
	}
	on, err = h.People.LinkPreviewsOf(t.Context(), me.UserID)
	if err != nil || on {
		t.Errorf("turned off: %v, %v", on, err)
	}
}
