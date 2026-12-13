// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package wire_test

import (
	"context"
	"encoding/json/v2"
	"testing"
	"time"
	"uuid"

	commandjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands/jobs"

	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands"
	assistantpostgres "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/wire"
)

// Each personal command runs through the queue: serve records the run as
// aiyori_app, the work role answers it as aiyori_work, reading the
// channel, a thread and the caller's read positions as the caller, and
// tells the caller through the outbox. So the work login holds exactly
// what the commands read.
func TestTheCommandsAreAnsweredThroughTheQueue(t *testing.T) {
	s := newStack(t)
	if err := s.runs.SetDefault(t.Context(), s.helper, nil, true); err != nil {
		t.Fatal(err)
	}
	bob, _ := identity.PrincipalFrom(s.bob)
	general := s.channel(chat.KindPublic, "general", bob.UserID)
	root, err := s.posts.Post(s.bob, general, chat.NewMessage{Markdown: "Release on Friday"})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := s.posts.Post(s.bob, general, chat.NewMessage{Markdown: "Notes are open", ThreadRootID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := reading.New(s.chats, testdb.ChatStore(s.pool)).MarkThreadRead(s.ada, root.ID, reply.ID); err != nil {
		t.Fatal(err)
	}
	commands := s.commands()
	private := s.channel(chat.KindPrivate, "plans", bob.UserID)
	if _, err := s.posts.Post(s.bob, private, chat.NewMessage{Markdown: "The plan"}); err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(s.ada)
	for _, tc := range []struct {
		channel uuid.UUID
		run     module.SlashRun
	}{
		{general, module.SlashRun{Name: "catchup"}}, {general, module.SlashRun{Name: "summarize", Arguments: "1d"}},
		{general, module.SlashRun{Name: "catchup", ThreadRootID: root.ID}},
		{general, module.SlashRun{Name: "ask", Arguments: "When?", ThreadRootID: root.ID}},
		{private, module.SlashRun{Name: "summarize", Arguments: "today"}},
	} {
		run := tc.run
		view, err := s.chats.Channel(s.ada, tc.channel)
		if err != nil {
			t.Fatal(err)
		}
		got, ok, err := commands.Run(s.ada, module.SlashContext{Caller: p, Channel: view}, run)
		if err != nil || !ok || got.AnswerID == (uuid.UUID{}) {
			t.Fatalf("/%s: %+v, %v, %v", run.Name, got, ok, err)
		}
		s.awaitCommand(got.AnswerID)
		answer, err := s.commandAnswers.Answer(t.Context(), got.AnswerID)
		if err != nil || answer.State != chat.AnswerDone || answer.Markdown != llm.FakeAnswer {
			t.Errorf("/%s %+v: %+v, %v", run.Name, run, answer, err)
		}
		if r, err := s.runs.Run(t.Context(), got.AnswerID); err != nil || r.State != chat.AnswerDone || r.Trigger != runs.TriggerCommand {
			t.Errorf("/%s run %+v, %v", run.Name, r, err)
		}
	}
	var told int
	if err := s.pool.Pool().QueryRow(t.Context(), "SELECT count(*) FROM outbox.outbox_entries WHERE routing_key = $1 AND message_type = $2",
		identity.UserTopic(s.adaID()), wire.CommandAnswerUpdated).Scan(&told); err != nil || told < 5 {
		t.Errorf("events on ada's topic: %d, %v", told, err)
	}
}

// commands is serve's half of the commands, as aiyori_app.
func (s *answerStack) commands() *commands.Commands {
	s.t.Helper()
	checker := billing.NewService(billing.Ports{
		Store: assistantpostgres.NewBilling(s.pool), Spend: assistanttest.NewSpend(), Sealer: assistanttest.Sealer{}, Channels: s.chats,
		Models: llmFake(s.t), Fallback: &billing.Fallback{Provider: llm.Fake},
	})
	return commands.NewCommands(commands.CommandPorts{
		Store: s.runs, Runs: s.runs, Accounts: s.ids, Models: llmFake(s.t), Billing: checker, Chat: withHistory{s.chats, s.lists}, People: s.ids,
		Answers: s.commandAnswers, Queue: s.queue,
	}, runs.DefaultLimits)
}

func llmFake(t *testing.T) *llm.Provider {
	t.Helper()
	p, err := llm.New(llm.Fake)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// awaitCommand waits for the end of the job of a command's run, as
// awaitAnswer does for an answer's.
func (s *answerStack) awaitCommand(runID uuid.UUID) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(s.t.Context(), time.Minute)
	defer cancel()
	for {
		select {
		case ev := <-s.done:
			var args struct {
				RunID uuid.UUID `json:"runId"`
			}
			if ev.Job == nil || ev.Job.Kind != commandjobs.CommandKind || json.Unmarshal(ev.Job.EncodedArgs, &args) != nil || args.RunID != runID {
				continue
			}
			if ev.Kind != river.EventKindJobCompleted {
				s.t.Fatalf("the command's job ended with %s: %v", ev.Kind, ev.Job.Errors)
			}
			return
		case <-ctx.Done():
			s.t.Fatal("the command's job did not end")
		}
	}
}
