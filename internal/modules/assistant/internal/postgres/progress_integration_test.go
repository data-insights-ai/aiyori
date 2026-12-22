// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The api, erasing a person, drops the rounds kept of their answers, which
// it may not read, and no one else's.
func TestAnErasedPersonsRoundsGo(t *testing.T) {
	app, name := testdb.New(t)
	work := postgres.NewStore(testdb.Pool(t, name, "aiyori_work"))
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	ada := progress.Kept{RunID: uuid.NewV7(), RequestedBy: uuid.NewV7(), Text: "Hers", At: at}
	bob := progress.Kept{RunID: uuid.NewV7(), RequestedBy: uuid.NewV7(), Text: "His", At: at}
	for _, p := range []progress.Kept{ada, bob} {
		if err := work.KeepProgress(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	if err := postgres.NewHooks(app, outbox.NewWriter(outbox.Table(app), nil), nil).ErasePerson(t.Context(), ada.RequestedBy, at); err != nil {
		t.Fatal(err)
	}
	if _, err := work.Progress(t.Context(), ada.RunID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("ada's: %v", err)
	}
	if _, err := work.Progress(t.Context(), bob.RunID); err != nil {
		t.Errorf("bob's: %v", err)
	}
	if _, err := postgres.NewStore(app).Progress(t.Context(), bob.RunID); err == nil {
		t.Error("the api reads an answer's rounds")
	}
}
