// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A person's searches through the API have no channel and count apart
// from their answers. Usage by channel shows them as a row of their own.
func TestSearchRunsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	store, bills := postgres.NewStore(pool), postgres.NewBilling(pool)
	ctx := t.Context()
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	ada := uuid.NewV7()
	run := func(trigger runs.Trigger, assistantID, channelID uuid.UUID) runs.Run {
		return runs.Run{
			ID: uuid.NewV7(), AssistantID: assistantID, ChannelID: channelID, RequestedBy: ada, Trigger: trigger,
			Payer: runs.PayerPersonal, State: chat.AnswerWriting, StartedAt: at,
		}
	}
	search := run(runs.TriggerSearch, uuid.UUID{}, uuid.UUID{})
	if started, err := store.StartRun(ctx, search, 1); !started || err != nil {
		t.Fatal(started, err)
	}
	if started, err := store.StartRun(ctx, run(runs.TriggerSearch, uuid.UUID{}, uuid.UUID{}), 1); started || err != nil {
		t.Errorf("a second search in the hour: %v, %v", started, err)
	}
	if started, err := store.StartRun(ctx, run(runs.TriggerCommand, uuid.NewV7(), uuid.NewV7()), 1); !started || err != nil {
		t.Errorf("an answer counted the search: %v, %v", started, err)
	}
	// A search within a run and an embedding are stored; no hourly limit
	// holds them (embeddings.Service starts them without one).
	for _, r := range []runs.Run{run(runs.TriggerSearch, uuid.NewV7(), uuid.NewV7()), run(runs.TriggerEmbed, uuid.UUID{}, uuid.NewV7())} {
		if started, err := store.StartRun(ctx, r, 100); !started || err != nil {
			t.Errorf("a %s run: %v, %v", r.Trigger, started, err)
		}
	}
	search.State, search.Usage = chat.AnswerDone, runs.Usage{Model: "text-embedding-3-small", InputTokens: 3, CostUSD: 0.0001}
	if err := store.FinishRun(ctx, search); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Run(ctx, search.ID); err != nil || got.ChannelID != (uuid.UUID{}) || got.Trigger != runs.TriggerSearch {
		t.Errorf("run %+v, %v", got, err)
	}
	rows, err := bills.Usage(ctx, billing.UsageQuery{From: at.Add(-time.Hour), To: at.Add(time.Hour), By: billing.ByChannel})
	found := false
	for _, r := range rows {
		found = found || r.Group == "searches" && r.Runs == 1
	}
	if err != nil || !found {
		t.Errorf("usage by channel %+v, %v", rows, err)
	}

}

// The search model is one row, none at first and none once turned off.
func TestTheSearchModelAgainstPostgreSQL(t *testing.T) {
	bills := postgres.NewBilling(must(testdb.New(t)))
	ctx := t.Context()
	at, ada := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC), uuid.NewV7()
	if m, err := bills.SearchModel(ctx); err != nil || m.On() {
		t.Errorf("a new database's search model %+v, %v", m, err)
	}
	on := embeddings.SearchModel{Provider: "openai", Model: "text-embedding-3-small"}
	if err := bills.SetSearchModel(ctx, on, ada, at, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if err := bills.SetSearchModel(ctx, embeddings.SearchModel{}, ada, at, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if m, err := bills.SearchModel(ctx); err != nil || m.On() {
		t.Errorf("after turning it off %+v, %v", m, err)
	}
}
