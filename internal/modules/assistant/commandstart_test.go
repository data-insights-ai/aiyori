// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands"
	commandjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Over the hourly limit the caller gets the refusal and no answer to
// wait for, also when its answer cannot be deleted: that is logged, and
// the answer expires unread.
func TestARefusedCommandNamesNoAnswer(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "hello")
	a.limits.PerPersonPerHour = 1
	if got, _, err := a.run(a.ada, a.general, module.SlashRun{Name: "catchup"}); err != nil || got.Problem != "" {
		t.Fatalf("the first: %+v, %v", got, err)
	}
	a.stored.DeleteErr = errors.New("redis down")
	var log bytes.Buffer
	commands := commands.NewCommands(commands.CommandPorts{
		Store: a.store, Runs: a.runs, Accounts: a.identities, Models: a.models, Billing: a.bills, Chat: a.chats, People: a.identities,
		Answers: a.stored, Queue: a.queue, Log: slog.New(slog.NewTextHandler(&log, nil)), Now: func() time.Time { return a.now },
	}, a.limits)
	got, _, err := commands.Run(a.ada, a.at(a.ada, a.general), module.SlashRun{Name: "catchup"})
	if err != nil || got.Problem != string(chat.ProblemRateLimited) || got.AnswerID != (uuid.UUID{}) {
		t.Errorf("over the limit: %+v, %v", got, err)
	}
	if !strings.Contains(log.String(), "level=WARN") || !strings.Contains(log.String(), "redis down") || len(a.queue.Take()) != 0 {
		t.Errorf("log %q", log.String())
	}
}

// A run that cannot be handed to the work role is closed as failed and
// its answer deleted; the caller gets the error.
func TestACommandThatCannotBeEnqueuedIsClosed(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "hello")
	a.queue.Err = errors.New("database down")
	if _, _, err := a.run(a.ada, a.general, module.SlashRun{Name: "catchup"}); !errors.Is(err, a.queue.Err) {
		t.Errorf("err %v", err)
	}
	runs := a.runs.All()
	if len(runs) != 1 || runs[0].State != chat.AnswerFailed || runs[0].Problem != chat.ProblemFailed {
		t.Fatalf("runs %+v", runs)
	}
	if _, err := a.stored.Answer(t.Context(), runs[0].ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("answer %v", err)
	}
}

// An answer dismissed before its job runs closes the run without a
// call; a job that runs again for a closed run does nothing.
func TestAJobAnswersOnceAndNotWhatWasDismissed(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "hello")
	a.hold = true
	got, _, _ := a.run(a.ada, a.general, module.SlashRun{Name: "catchup"})
	service := assistant.NewService(a.store, a.identities, a.models, a.billing, assistant.WithCommandAnswers(a.stored))
	if err := service.DismissCommandAnswer(a.ada, got.AnswerID); err != nil {
		t.Fatal(err)
	}
	a.work()
	if r, _ := a.runs.Recorded(got.AnswerID); r.State != chat.AnswerFailed || len(a.writer.Calls()) != 0 {
		t.Errorf("run %+v, %d calls", r, len(a.writer.Calls()))
	}
	if err := a.commandWorker().Answer(t.Context(), got.AnswerID); err != nil || len(a.writer.Calls()) != 0 || len(a.live.Told()) != 0 {
		t.Errorf("again: %v, %d calls", err, len(a.writer.Calls()))
	}
}

// The sweep closes, as timed out with what it wrote, a command's run
// still writing after RunTimeout whose job is gone, and leaves one whose
// job waits.
func TestTheSweepClosesACommandWhoseJobIsGone(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "hello")
	a.hold = true
	lost, _, _ := a.run(a.ada, a.general, module.SlashRun{Name: "catchup"})
	waiting, _, _ := a.run(a.ada, a.general, module.SlashRun{Name: "summarize", Arguments: "1d"})
	a.queue.Take()
	worker := a.commandWorker()
	a.now = a.now.Add(a.limits.RunTimeout + time.Second)
	sweep := commandjobs.CommandSweeper{
		Runs: a.runs, Commands: worker, After: a.limits.RunTimeout, Now: func() time.Time { return a.now },
		Live: func(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
			return map[uuid.UUID]bool{waiting.AnswerID: true}, nil
		},
	}
	if n, err := sweep.Sweep(t.Context()); err != nil || n != 1 {
		t.Errorf("closed %d, %v", n, err)
	}
	r, _ := a.runs.Recorded(lost.AnswerID)
	answer, _ := a.answerOf(a.ada, lost)
	if r.State != chat.AnswerFailed || r.Problem != chat.ProblemTimedOut || answer.State != chat.AnswerFailed {
		t.Errorf("lost: %+v, %+v", r, answer)
	}
	if r, _ := a.runs.Recorded(waiting.AnswerID); r.State != chat.AnswerWriting {
		t.Errorf("waiting: %+v", r)
	}
	if told := a.live.Told(); len(told) != 1 || told[0].AnswerID != lost.AnswerID || told[0].UserID != a.adaID {
		t.Errorf("told %+v", told)
	}
}

// settled records what billing settles, around the billing in use.
type settled struct {
	*billing.Service
	costs []float64
}

func (s *settled) Settle(ctx context.Context, c runs.Charge, costUSD float64) {
	s.costs = append(s.costs, costUSD)
	s.Service.Settle(ctx, c, costUSD)
}

// Dismissing an answer while it streams stops its call after the first
// piece, and the run settles what the provider reported for the call,
// or, when it reported nothing, the writer's estimate: never nothing.
func TestDismissingAnAnswerStopsItsCallAndPaysForIt(t *testing.T) {
	for _, silent := range []bool{false, true} {
		a := newCommands(t)
		a.markDefault(a.admin, a.helper.ID, true)
		a.post(a.ada, a.general, "hello")
		spy := &settled{Service: a.bills}
		a.billing = spy
		a.writer.Pieces, a.limits.FlushEvery = []string{"one ", "two ", "three ", "four"}, 0
		a.writer.Silent, a.writer.Estimated = silent, runs.Usage{InputTokens: 300, OutputTokens: 10, CostUSD: 0.0009}
		a.hold = true
		got, _, _ := a.run(a.ada, a.general, module.SlashRun{Name: "catchup"})
		service := assistant.NewService(a.store, a.identities, a.models, a.billing, assistant.WithCommandAnswers(a.stored))
		a.live.Each = func(assistanttest.Told) {
			if err := service.DismissCommandAnswer(a.ada, got.AnswerID); err != nil {
				t.Fatal(err)
			}
		}
		a.work()
		want := a.writer.Usage
		if silent {
			want = a.writer.Estimated
		}
		r, _ := a.runs.Recorded(got.AnswerID)
		if r.State != chat.AnswerFailed || r.Usage.CostUSD != want.CostUSD || r.Usage.InputTokens != want.InputTokens || len(a.live.Told()) != 1 {
			t.Errorf("silent %v: run %+v, %d events", silent, r, len(a.live.Told()))
		}
		if len(spy.costs) != 1 || spy.costs[0] != want.CostUSD || spy.costs[0] == 0 {
			t.Errorf("silent %v: settled %v, want %v", silent, spy.costs, want.CostUSD)
		}
		if _, err := a.stored.Answer(t.Context(), got.AnswerID); !errors.Is(err, assistant.ErrNotFound) {
			t.Errorf("answer written again: %v", err)
		}
	}
}

// A caller disabled after the command was accepted is not read for: the
// run closes as noAccess with no call.
func TestACallerDisabledBeforeTheJobGetsNoAnswer(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "hello")
	a.hold = true
	got, _, _ := a.run(a.ada, a.general, module.SlashRun{Name: "catchup"})
	now := time.Now()
	if err := a.accounts.SetUserDisabled(t.Context(), a.adaID, &now); err != nil {
		t.Fatal(err)
	}
	a.work()
	r, _ := a.runs.Recorded(got.AnswerID)
	answer, _ := a.stored.Answer(t.Context(), got.AnswerID)
	if r.State != chat.AnswerFailed || r.Problem != chat.ProblemNoAccess || answer.Problem != chat.ProblemNoAccess || len(a.writer.Calls()) != 0 {
		t.Errorf("run %+v, answer %+v, %d calls", r, answer, len(a.writer.Calls()))
	}
}
