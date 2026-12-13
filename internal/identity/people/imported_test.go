// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// An import fills only the preferences still at their default: what the
// person chose in Aiyori stays, also when the import runs again.
func TestAnImportFillsOnlyDefaultPreferences(t *testing.T) {
	h := newHarness(t)
	ada := h.As(h.Admin().Token)
	me, _ := identity.PrincipalFrom(ada)
	if _, err := h.People.UpdateMyPreferences(ada, people.PreferencesChange{Theme: new("light")}); err != nil {
		t.Fatal(err)
	}
	from := identity.Preferences{Theme: "dark", Density: "compact", Language: "de", TimeFormat: "h24"}
	for range 2 {
		if err := h.People.ImportPreferences(t.Context(), me.UserID, from); err != nil {
			t.Fatal(err)
		}
	}
	want := identity.DefaultPreferences
	want.Theme, want.Density, want.Language, want.TimeFormat = "light", "compact", "de", "h24"
	if got, _ := h.People.MyPreferences(ada); got != want {
		t.Errorf("preferences %+v, want %+v", got, want)
	}
	if _, err := h.People.UpdateMyPreferences(ada, people.PreferencesChange{Language: new("es")}); err != nil {
		t.Fatal(err)
	}
	if err := h.People.ImportPreferences(t.Context(), me.UserID, from); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.People.MyPreferences(ada); got.Language != "es" {
		t.Errorf("an import again undid the person's language: %+v", got)
	}
}
