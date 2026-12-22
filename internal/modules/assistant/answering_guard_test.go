// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// conversations is the chat service with failures put in its way.
type conversations struct {
	chatParts
	// encrypted makes the channel end-to-end encrypted.
	encrypted bool
	// closing, when set, fails the next write that closes an answer.
	closing error
}

func (c *conversations) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	v, err := c.chatCore.Channel(ctx, id)
	v.Encrypted = v.Encrypted || c.encrypted
	return v, err
}

func (c *conversations) WriteAnswer(ctx context.Context, replyID uuid.UUID, text string, a chat.Answer) error {
	if err := c.closing; err != nil && !a.Open() {
		c.closing = nil
		return err
	}
	return c.answersPart.WriteAnswer(ctx, replyID, text, a)
}

func (a *rig) answererOn(chats runs.Conversations) *answering.Answerer {
	return a.answererWith(chats, a.rules, a.writer)
}

// answererWith answers on chats, keeps confirmations in confirmations and
// calls the model through writer.
func (a *rig) answererWith(chats runs.Conversations, confirmations runs.Confirmations, writer runs.Writer) *answering.Answerer {
	record := a.record
	if record == nil {
		record = a.runs
	}
	return answering.NewAnswerer(answering.AnswererPorts{
		Turn: answering.TurnPorts{
			Store: a.store, Runs: record, Accounts: a.identities, Models: a.models, Writer: writer, Chat: chats, People: a.identities,
			Summaries: a.summaries, Callers: a.identities, Audit: a.audit,
		},
		Tools: answering.ToolPorts{
			Hooks: hooks.NewService(hooks.Ports{Store: a.rules}), Skills: a.skills, SkillProposals: a.proposals, Connectors: a.conns, ModuleTools: a.modules,
			Reminders: a.reminders, Later: a.later, LongJobs: a.longJobs, Memory: a.memory, Polls: a.polls, Browser: a.browser,
			Workspace: a.files, Command: a.command, Fetcher: a.fetcher, Searcher: a.searcher, Search: a.search, Questions: a.questions, Handbook: a.handbook,
			On: a.on,
		},
		Spend: answering.SpendPorts{Billing: a.billing, Slots: a.slots, Spent: a.logged.Spent},
		Waits: answering.WaitPorts{Confirmations: confirmations, Progress: a.runs, SandboxRuns: a.scripts, Sandbox: a.sandbox, Stops: a.stops, Held: a.previews},
		Now:   func() time.Time { return a.now },
	}, a.limits)
}

func TestAFailedCallStillRecordsWhatItUsed(t *testing.T) {
	a := newAnswers(t)
	a.writer.Err = assistant.ErrUnavailable
	j := a.ask(mention(a.helper.ID)+" hi", uuid.UUID{})
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if run, _ := a.runs.Recorded(j.ReplyID); run.Problem != chat.ProblemUnavailable || run.Usage.InputTokens != 120 || run.Usage.CostUSD != 0.0004 {
		t.Errorf("run %+v", run)
	}
}

// A job that fails after its call runs again; both calls are paid, so
// the run adds up their usage.
func TestARetriedRunAddsUpTheUsageOfEachCall(t *testing.T) {
	a := newAnswers(t)
	j := a.ask(mention(a.helper.ID)+" hi", uuid.UUID{})
	chats := &conversations{chatParts: a.chats, closing: errors.New("database gone")}
	answerer := a.answererOn(chats)
	if err := answerer.Answer(t.Context(), j); err == nil {
		t.Fatal("the first attempt closed its answer")
	}
	if err := answerer.Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	run, _ := a.runs.Recorded(j.ReplyID)
	if len(a.writer.Calls()) != 2 || run.Usage.InputTokens != 240 || run.Usage.CostUSD != 0.0008 || run.State != chat.AnswerDone {
		t.Errorf("%d calls, run %+v", len(a.writer.Calls()), run)
	}
}

func TestTheModelAnswersOnlyTheMention(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(*rig, chat.AnswerJob, *conversations)
		want    chat.AnswerProblem
	}{
		"the mention was deleted": {func(a *rig, j chat.AnswerJob, _ *conversations) {
			if err := a.chats.Delete(a.ada, j.MessageID); err != nil {
				a.t.Fatal(err)
			}
		}, chat.ProblemFailed},
		"the conversation is encrypted": {func(_ *rig, _ chat.AnswerJob, c *conversations) {
			c.encrypted = true
		}, chat.ProblemNoAccess},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAnswers(t)
			a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: "before"}) //nolint:errcheck // context only
			a.chatStore.Jobs()
			j := a.ask(mention(a.helper.ID)+" hi", uuid.UUID{})
			chats := &conversations{chatParts: a.chats}
			tc.prepare(a, j, chats)
			if err := a.answererOn(chats).Answer(t.Context(), j); err != nil {
				t.Fatal(err)
			}
			if len(a.writer.Calls()) != 0 {
				t.Error("the model was called")
			}
			if run, _ := a.runs.Recorded(j.ReplyID); run.State != chat.AnswerFailed || run.Problem != tc.want {
				t.Errorf("run %+v, want %s", run, tc.want)
			}
		})
	}
}

// Losing the right to write stops a run: before the model is called, and
// at the next flush once it streams.
func TestAnAssistantThatLosesAccessStops(t *testing.T) {
	for name, tc := range map[string]struct {
		lose  func(*rig)
		early bool
		want  chat.AnswerProblem
	}{
		"removed before the call":  {func(a *rig) { a.remove() }, true, chat.ProblemNoAccess},
		"removed while it streams": {func(a *rig) { a.remove() }, false, chat.ProblemNoAccess},
		"disabled while it streams": {func(a *rig) {
			if _, err := a.service.SetDisabled(a.admin, a.helper.ID, true); err != nil {
				a.t.Fatal(err)
			}
		}, false, chat.ProblemDisabled},
	} {
		t.Run(name, func(t *testing.T) { losesAccess(t, tc.lose, tc.early, tc.want) })
	}
}

// losesAccess runs an answer whose assistant loses its access, before the
// call (early) or after the first flush, and checks how it ends.
func losesAccess(t *testing.T, lose func(*rig), early bool, want chat.AnswerProblem) {
	a := newAnswers(t)
	a.writer.Pieces = []string{"one ", "two ", "three"}
	j := a.ask(mention(a.helper.ID)+" hi", uuid.UUID{})
	if early {
		lose(a)
	} else {
		pieces := 0
		a.writer.Each = func() {
			a.now = a.now.Add(a.limits.FlushEvery)
			if pieces++; pieces == 2 {
				lose(a)
			}
		}
	}
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if early && len(a.writer.Calls()) != 0 {
		t.Error("the model was called for an assistant that may not write")
	}
	got := a.reply(j)
	if got.Answer.State != chat.AnswerFailed || got.Answer.Problem != want || got.Markdown == "one two three" {
		t.Errorf("answer %+v %q, want %s", got.Answer, got.Markdown, want)
	}
}

func (a *rig) remove() {
	if err := a.chats.RemoveMember(a.ada, a.general, a.helper.ID); err != nil {
		a.t.Fatal(err)
	}
}

func TestAPersonStartsSoManyRunsAnHour(t *testing.T) {
	a := newAnswers(t)
	a.limits.PerPersonPerHour = 1
	earlier := runs.Run{ID: uuid.NewV7(), RequestedBy: a.adaID, StartedAt: a.now.Add(-30 * time.Minute)}
	if _, err := a.runs.StartRun(t.Context(), earlier, 1); err != nil {
		t.Fatal(err)
	}
	j := a.ask(mention(a.helper.ID)+" hi", uuid.UUID{})
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	got := a.reply(j)
	want := answerStatus{State: chat.AnswerFailed, Problem: chat.ProblemRateLimited, For: j.RequestedBy, To: j.MessageID}
	if len(a.writer.Calls()) != 0 || bare(got.Answer) != want {
		t.Errorf("answer %+v after %d calls", got.Answer, len(a.writer.Calls()))
	}

	a.now = a.now.Add(time.Hour)
	k := a.ask(mention(a.helper.ID)+" later", uuid.UUID{})
	if err := a.answerer().Answer(t.Context(), k); err != nil {
		t.Fatal(err)
	}
	if got := a.reply(k); got.Answer.State != chat.AnswerDone {
		t.Errorf("an hour later %+v", got.Answer)
	}
}

// The log shows what a run cost: each paid call adds its cost to the
// invocation of the answer.
func TestTheInvocationLogsWhatARunCost(t *testing.T) {
	a := newAnswers(t)
	j := a.ask(mention(a.helper.ID)+" hi", uuid.UUID{})
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	for _, inv := range a.invocations.Invocations() {
		if inv.ReplyID == j.ReplyID {
			if inv.Cost == nil || *inv.Cost != 0.0004 {
				t.Errorf("the invocation's cost %v", inv.Cost)
			}
			return
		}
	}
	t.Errorf("no invocation of the answer in %+v", a.invocations.Invocations())
}
