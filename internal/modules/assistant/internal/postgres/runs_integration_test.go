// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A run is recorded and finished with its usage; when its job runs again
// it keeps its start and adds the new usage, and it counts once.
func TestRunsAgainstPostgreSQL(t *testing.T) {
	store := postgres.NewStore(must(testdb.New(t)))
	ctx := t.Context()
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	run := runs.Run{
		ID: uuid.NewV7(), AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(), RequestedBy: uuid.NewV7(),
		Trigger: runs.TriggerMention, Payer: runs.PayerChannel, State: chat.AnswerWriting, StartedAt: at,
	}
	if started, err := store.StartRun(ctx, run, 30); !started || err != nil {
		t.Fatal(started, err)
	}
	end := at.Add(time.Second)
	run.State, run.Problem, run.FinishedAt = chat.AnswerDone, chat.ProblemCutOff, &end
	run.Usage = runs.Usage{
		Model: "claude-haiku-5", InputTokens: 1200, OutputTokens: 300, CacheReadTokens: 5, CacheWriteTokens: 7, CostUSD: 0.00123456,
		Tools: []string{"read_thread", "read_skill"}, Skills: []string{"brand"},
	}
	run.CompactionFailed, run.AssistantVersion = true, 2
	if err := store.FinishRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	got, err := store.Run(ctx, run.ID)
	if err != nil || !sameUsage(got.Usage, run.Usage) || got.AssistantVersion != 2 || !got.CompactionFailed || got.RequestedBy != run.RequestedBy ||
		got.State != chat.AnswerDone || got.Problem != chat.ProblemCutOff || !got.FinishedAt.Equal(end) {
		t.Errorf("run %+v, %v", got, err)
	}
	if started, err := store.StartRun(ctx, run, 30); !started || err != nil {
		t.Fatal(started, err)
	}
	again, _ := store.Run(ctx, run.ID)
	if again.State != chat.AnswerWriting || again.FinishedAt != nil || again.Problem != "" || !sameUsage(again.Usage, run.Usage) {
		t.Errorf("a retried run %+v", again)
	}
	// The retry's call is paid too: its usage adds to the first one's, and
	// the failed compaction of the first stays recorded.
	run.State, run.Problem, run.CompactionFailed = chat.AnswerDone, "", false
	run.Usage = runs.Usage{InputTokens: 100, OutputTokens: 10, CostUSD: 0.0001, Tools: []string{"react"}}
	run.AssistantVersion = 0
	if err := store.FinishRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	sum := runs.Usage{
		Model: "claude-haiku-5", InputTokens: 1300, OutputTokens: 310, CacheReadTokens: 5, CacheWriteTokens: 7, CostUSD: 0.00133456,
		Tools: []string{"react", "read_skill", "read_thread"}, Skills: []string{"brand"},
	}
	// Each tool once, and the version of the first attempt stays.
	if got, _ := store.Run(ctx, run.ID); !sameUsage(got.Usage, sum) || got.AssistantVersion != 2 || !got.CompactionFailed {
		t.Errorf("usage of both attempts %+v, want %+v", got.Usage, sum)
	}
	// A retried run starts again even at its person's limit.
	if started, err := store.StartRun(ctx, run, 1); !started || err != nil {
		t.Errorf("a retry at the limit: %v, %v", started, err)
	}
	if _, err := store.Run(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("unknown run: %v", err)
	}
}

// Two runs of one person that start together at 29 of 30 runs an hour:
// the advisory lock lets exactly one through, on any replica.
func TestTheHourlyLimitHoldsForRunsStartingTogether(t *testing.T) {
	pool, name := testdb.New(t)
	store := postgres.NewStore(pool)
	ctx := t.Context()
	person := uuid.NewV7()
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	newRun := func(start time.Time) runs.Run {
		return runs.Run{
			ID: uuid.NewV7(), AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(), RequestedBy: person,
			Trigger: runs.TriggerMention, Payer: runs.PayerChannel, State: chat.AnswerWriting, StartedAt: start,
		}
	}
	for i := range 29 {
		if started, err := store.StartRun(ctx, newRun(at.Add(-time.Duration(i)*time.Minute)), 30); !started || err != nil {
			t.Fatal(i, started, err)
		}
	}
	// Each store on a pool of its own, as two replicas would be.
	other := testdb.Pool(t, name, "aiyori_app")
	stores := []*postgres.Store{store, postgres.NewStore(other)}
	results := make(chan bool, 2)
	errs := make(chan error, 2)
	var ready sync.WaitGroup
	ready.Add(2)
	for _, s := range stores {
		go func() {
			ready.Done()
			ready.Wait()
			started, err := s.StartRun(ctx, newRun(at.Add(time.Second)), 30)
			results <- started
			errs <- err
		}()
	}
	started := 0
	for range stores {
		if <-results {
			started++
		}
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if started != 1 {
		t.Errorf("%d of two runs at 29 started", started)
	}
}

func must[T, U any](v T, _ U) T { return v }

// Observe runs count per channel, never against a person: a channel at
// its observe rate starts no more, while the person's own runs and
// another channel's observe runs still start.
func TestObserveRunsCountPerChannel(t *testing.T) {
	store := postgres.NewStore(must(testdb.New(t)))
	ctx := t.Context()
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	observer, channel := uuid.NewV7(), uuid.NewV7()
	run := func(trigger runs.Trigger, channelID uuid.UUID) runs.Run {
		return runs.Run{
			ID: uuid.NewV7(), AssistantID: observer, ChannelID: channelID, MessageID: uuid.NewV7(), RequestedBy: observer,
			Trigger: trigger, Payer: runs.PayerChannel, State: chat.AnswerWriting, StartedAt: at,
		}
	}
	if started, err := store.StartRun(ctx, run(runs.TriggerObserve, channel), 1); !started || err != nil {
		t.Fatal(started, err)
	}
	if started, err := store.StartRun(ctx, run(runs.TriggerObserve, channel), 1); started || err != nil {
		t.Errorf("over the channel's rate: %v, %v", started, err)
	}
	if started, err := store.StartRun(ctx, run(runs.TriggerObserve, uuid.NewV7()), 1); !started || err != nil {
		t.Errorf("another channel: %v, %v", started, err)
	}
	if started, err := store.StartRun(ctx, run(runs.TriggerObserveReply, channel), 1); !started || err != nil {
		t.Errorf("an answer counts apart from the decisions: %v, %v", started, err)
	}
	if n, oldest, err := store.ObserveWindow(ctx, channel, runs.TriggerObserve, at.Add(-time.Hour)); n != 1 || !oldest.Equal(at) || err != nil {
		t.Errorf("window %d, %v, %v", n, oldest, err)
	}
	// A person's mention counts by that person, not the channel's observe runs.
	mention := run(runs.TriggerMention, channel)
	mention.RequestedBy, mention.Payer = uuid.NewV7(), runs.PayerChannel
	if started, err := store.StartRun(ctx, mention, 1); !started || err != nil {
		t.Errorf("a run counted by its person: %v, %v", started, err)
	}
}

// A slash command's run has no message and is the personal side's; the
// table refuses a command run with a message and a mention without one.
func TestACommandRunHasNoMessage(t *testing.T) {
	store := postgres.NewStore(must(testdb.New(t)))
	ctx := t.Context()
	run := runs.Run{
		ID: uuid.NewV7(), AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7(), RequestedBy: uuid.NewV7(),
		Trigger: runs.TriggerCommand, Payer: runs.PayerPersonal, State: chat.AnswerWriting, StartedAt: time.Now(),
	}
	if started, err := store.StartRun(ctx, run, 30); !started || err != nil {
		t.Fatal(started, err)
	}
	got, err := store.Run(ctx, run.ID)
	if err != nil || got.MessageID != (uuid.UUID{}) || got.Trigger != runs.TriggerCommand || got.Payer != runs.PayerPersonal {
		t.Errorf("run %+v, %v", got, err)
	}
	withMessage := run
	withMessage.ID, withMessage.MessageID = uuid.NewV7(), uuid.NewV7()
	if _, err := store.StartRun(ctx, withMessage, 30); err == nil {
		t.Error("a command run with a message was stored")
	}
	mention := run
	mention.ID, mention.Trigger, mention.Payer = uuid.NewV7(), runs.TriggerMention, runs.PayerChannel
	if _, err := store.StartRun(ctx, mention, 30); err == nil {
		t.Error("a mention's run without a message was stored")
	}
}

// sameUsage compares usages with their tools and skills in the store's
// order, sorted.
func sameUsage(a, b runs.Usage) bool {
	sorted := func(s []string) []string { return slices.Sorted(slices.Values(s)) }
	return slices.Equal(sorted(a.Tools), sorted(b.Tools)) && slices.Equal(sorted(a.Skills), sorted(b.Skills)) &&
		a.Model == b.Model && a.InputTokens == b.InputTokens && a.OutputTokens == b.OutputTokens && a.CacheReadTokens == b.CacheReadTokens &&
		a.CacheWriteTokens == b.CacheWriteTokens && a.CostUSD == b.CostUSD && a.CutOff == b.CutOff
}
