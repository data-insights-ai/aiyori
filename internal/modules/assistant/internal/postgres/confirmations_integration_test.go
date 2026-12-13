// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A person's decision holds only for the row the api read and showed
// them: a call, answer, asker or time the work role wrote in its place
// decides nothing, and the work role cannot delete a call that waits to
// write another one.
func TestADecisionHoldsOnlyForTheCallShown(t *testing.T) {
	app, name := testdb.New(t)
	pool := testdb.Pool(t, name, "aiyori_work")
	queue := &resumedJobs{}
	work := postgres.NewHooks(pool, outbox.NewWriter(outbox.Table(pool), nil), queue)
	api := postgres.NewHooks(app, outbox.NewWriter(outbox.Table(app), nil), queue)
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	c := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationPerson, Call: runs.ToolCall{ID: "1", Name: "travel__send_message", Input: map[string]any{"to": "ada"}},
		Job:    chat.AnswerJob{ReplyID: uuid.NewV7(), ChannelID: uuid.NewV7(), AssistantID: uuid.NewV7(), RequestedBy: uuid.NewV7(), Asked: chat.AskedByMention},
		Target: "connectors/travel", State: runs.ConfirmationPending, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
	}
	if err := work.Ask(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Pool().Exec(t.Context(), "DELETE FROM assistant.confirmations WHERE id = $1", c.ID); err == nil {
		t.Error("the work role deleted a call that waits")
	}
	swapped, otherReply, later := c, c, c
	swapped.Call.Input = map[string]any{"to": "eve"}
	otherReply.Job.ReplyID = uuid.NewV7()
	later.CreatedAt = at.Add(time.Minute)
	for _, shown := range []runs.Confirmation{swapped, otherReply, later} {
		if decided, err := api.Decide(t.Context(), shown, runs.ConfirmationConfirmed, false, at); err != nil || decided {
			t.Errorf("decided %+v: %v, %v", shown, decided, err)
		}
	}
	if decided, err := api.Decide(t.Context(), c, runs.ConfirmationConfirmed, false, at); err != nil || !decided {
		t.Fatalf("decide: %v, %v", decided, err)
	}
	if got, err := api.Confirmation(t.Context(), c.ID); err != nil || got.ConfirmedBy != c.Job.RequestedBy {
		t.Errorf("the yes names %v: %v", got.ConfirmedBy, err)
	}
	forge := "UPDATE assistant.confirmations SET confirmed_by = $2, spent_at = NULL WHERE id = $1"
	if _, err := pool.Pool().Exec(t.Context(), forge, c.ID, uuid.NewV7()); err == nil {
		t.Error("the work role wrote a yes")
	}
	for i, want := range []bool{true, false} {
		if spent, err := api.Spend(t.Context(), c.ID, at); err != nil || spent != want {
			t.Errorf("spend %d: %v, %v", i, spent, err)
		}
	}
	if _, err := pool.Pool().Exec(t.Context(), "DELETE FROM assistant.confirmations WHERE id = $1", c.ID); err != nil {
		t.Errorf("the work role keeps a decided call: %v", err)
	}
}
