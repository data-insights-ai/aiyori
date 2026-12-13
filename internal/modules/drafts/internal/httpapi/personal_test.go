// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/internal/httpapi"
)

// A person's export holds their drafts as the contract describes them;
// the retention sweep takes those not saved for the maximum age, their
// erasure the rest.
func TestThePersonalPartExportsAndErasesTheDrafts(t *testing.T) {
	now := time.Now()
	store := draftstest.NewStore()
	person := uuid.NewV7()
	_, err := store.SaveDraft(t.Context(), drafts.Draft{ID: uuid.NewV7(), UserID: person, ChannelID: uuid.NewV7(), Markdown: "not sent yet", UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	old := drafts.Draft{ID: uuid.NewV7(), UserID: person, ChannelID: uuid.NewV7(), Markdown: "forgotten", UpdatedAt: now.Add(-48 * time.Hour)}
	if _, err := store.SaveDraft(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	part := httpapi.Personal(drafts.NewService(store, nil, drafts.WithClock(func() time.Time { return now })), 24*time.Hour)
	removed, err := part.Retain(t.Context(), module.Retention{Now: now})
	if err != nil || removed["drafts"] != 1 {
		t.Errorf("retention removed %v, %v; want the old draft", removed, err)
	}
	if part.Stage != module.StageData {
		t.Error("a draft writes nothing in the person's name: it erases with the data")
	}
	got := moduletest.Export(t, drafts.ModuleName, part, person)
	if len(got.Drafts) != 1 || got.Drafts[0].Text != "not sent yet" {
		t.Fatalf("exported %+v", got.Drafts)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if got = moduletest.Export(t, drafts.ModuleName, part, person); len(got.Drafts) != 0 {
		t.Errorf("after the erasure %+v", got.Drafts)
	}
}
