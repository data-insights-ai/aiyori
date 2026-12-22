// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
)

// newCommands is the mention world on the real clock, since chat stamps
// messages with it, and /summarize and /ask look back from now.
func newCommands(t *testing.T) *rig {
	t.Helper()
	a := newAnswers(t)
	a.now = time.Now()
	return a
}

// commands is serve's half: it checks with the billing in use and
// enqueues on a.queue.
func (a *rig) commands() *commands.Commands {
	checker, ok := a.billing.(runs.Checker)
	if !ok {
		a.t.Fatalf("billing %T checks nothing", a.billing)
	}
	return commands.NewCommands(commands.CommandPorts{
		Store: a.store, Runs: a.runs, Accounts: a.identities, Models: a.models, Billing: checker,
		Chat: a.chats, People: a.identities, Answers: a.stored, Queue: a.queue, ModuleTools: a.modules, Now: func() time.Time { return a.now },
	}, a.limits)
}

// commandWorker is the work role's half, on the same world.
func (a *rig) commandWorker() *commands.CommandWorker {
	return commands.NewCommandWorker(commands.CommandWorkerPorts{
		Store: a.store, Runs: a.runs, Accounts: a.identities, Callers: a.identities, Models: a.models, Billing: a.billing, Writer: a.writer,
		Chat: a.chats, People: a.identities, Answers: a.stored, Live: a.live, Audit: a.audit, Slots: a.slots,
		Skills: a.skills, SkillProposals: a.proposals, Connectors: a.conns, Memory: a.memory,
		Search: a.search, Questions: a.questions, ModuleTools: a.modules, Now: func() time.Time { return a.now },
	}, a.limits)
}

// work answers the jobs the commands enqueued, as the work role does: with
// no caller in the context.
func (a *rig) work() {
	a.t.Helper()
	for _, id := range a.queue.Take() {
		if err := a.commandWorker().Answer(a.t.Context(), id); err != nil {
			a.t.Fatalf("answer %v: %v", id, err)
		}
	}
}

// answerOf is the stored answer a command's result names, as its caller
// in ctx reads it.
func (a *rig) answerOf(ctx context.Context, got module.SlashResult) (assistant.CommandAnswer, error) {
	return assistant.NewService(a.store, a.identities, a.models, a.billing, assistant.WithCommandAnswers(a.stored)).CommandAnswer(ctx, got.AnswerID)
}

// at is where ctx's caller runs a command: a channel they are a member of,
// as integrations checks it.
func (a *rig) at(ctx context.Context, channelID uuid.UUID) module.SlashContext {
	a.t.Helper()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		a.t.Fatal(err)
	}
	c, err := a.chats.Channel(ctx, channelID)
	if err != nil {
		a.t.Fatal(err)
	}
	return module.SlashContext{Caller: p, Channel: c}
}

// run runs a command as ctx's caller and, unless a.hold, works its job.
func (a *rig) run(ctx context.Context, channelID uuid.UUID, run module.SlashRun) (module.SlashResult, bool, error) {
	got, ok, err := a.commands().Run(ctx, a.at(ctx, channelID), run)
	if !a.hold {
		a.work()
	}
	return got, ok, err
}

func (a *rig) markDefault(ctx context.Context, id uuid.UUID, on bool) {
	a.t.Helper()
	if _, err := a.service.Update(ctx, id, assistant.Change{Default: &on}); err != nil {
		a.t.Fatal(err)
	}
}

func (a *rig) post(ctx context.Context, channelID uuid.UUID, text string) chat.MessageView {
	a.t.Helper()
	m, err := a.chats.Post(ctx, channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		a.t.Fatal(err)
	}
	return m
}

// bob is a second member of #general.
func (a *rig) bob() (context.Context, uuid.UUID) {
	a.t.Helper()
	ctx, id := a.member()
	if _, err := a.chats.AddMember(a.ada, a.general, id); err != nil {
		a.t.Fatal(err)
	}
	return ctx, id
}

// Each command answers the caller alone, in the answer its result names:
// nothing is posted, the run is the personal side's, has no message and
// is the answer's id, and /catchup reads only what came after the
// caller's read position.
func TestEachPersonalCommandAnswersOnlyTheCaller(t *testing.T) {
	a := newCommands(t)
	a.governed()
	a.markDefault(a.admin, a.helper.ID, true)
	bob, _ := a.bob()
	old := a.post(a.ada, a.general, "old news")
	if err := reading.New(a.chats.chatCore, a.chatStore).MarkRead(a.ada, a.general, old.ID); err != nil {
		t.Fatal(err)
	}
	a.post(bob, a.general, "Release on Friday")
	before := len(a.messagesOf(a.general))
	for _, run := range []module.SlashRun{
		{Name: "catchup"}, {Name: "summarize", Arguments: "1d"}, {Name: "ask", Arguments: "When is the release?"},
	} {
		got, ok, err := a.run(a.ada, a.general, run)
		if err != nil || !ok || got != (module.SlashResult{Visibility: module.SlashPrivate, AssistantID: a.helper.ID, AnswerID: got.AnswerID}) {
			t.Errorf("/%s: %+v, %v, %v", run.Name, got, ok, err)
		}
		answer, err := a.answerOf(a.ada, got)
		_, isRun := a.runs.Recorded(got.AnswerID)
		if err != nil || !isRun || answer.Markdown != "Hello there." || answer.State != chat.AnswerDone || answer.AssistantID != a.helper.ID {
			t.Errorf("/%s answer %+v, %v", run.Name, answer, err)
		}
	}
	if n := len(a.messagesOf(a.general)); n != before {
		t.Errorf("%d messages after the commands, %d before", n, before)
	}
	calls := a.writer.Calls()
	if len(calls) != 3 || strings.Contains(promptOf(calls[0]), "old news") || !strings.Contains(promptOf(calls[0]), "Release on Friday") ||
		!strings.Contains(promptOf(calls[1]), "old news") || !strings.Contains(promptOf(calls[2]), "When is the release?") ||
		!strings.Contains(calls[2].System, "/ask") || strings.Contains(calls[2].System, "When is the release?") {
		t.Errorf("calls %+v", calls)
	}
	for _, c := range calls {
		layered(t, c.System)
	}
	recorded := a.runs.All()
	for _, r := range recorded {
		if r.Trigger != runs.TriggerCommand || r.Payer != runs.PayerPersonal || r.MessageID != (uuid.UUID{}) ||
			r.RequestedBy != a.adaID || r.ChannelID != a.general || r.State != chat.AnswerDone || r.Usage.InputTokens != 120 {
			t.Errorf("run %+v", r)
		}
	}
	entries := a.audit.Entries()
	if len(recorded) != 3 || len(entries) != 3 || entries[0].Action != audit.AssistantAnswered || entries[0].Details["command"] != "catchup" ||
		entries[0].Details["payer"] != "personal" || strings.Contains(entries[2].Details["command"], "release") {
		t.Errorf("runs %+v, audit %+v", recorded, entries)
	}
}

func (a *rig) messagesOf(channelID uuid.UUID) []chat.MessageView {
	a.t.Helper()
	page, err := a.chats.Messages(a.ada, channelID, uuid.UUID{}, 100)
	if err != nil {
		a.t.Fatal(err)
	}
	return page.Items
}

// A command reads as the caller: a channel, or a thread of one, that the
// caller cannot read gives noAccess before any model is called, even when
// the assistant could read it.
func TestACommandCannotReadAChannelTheCallerCannotRead(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	bob, _ := a.member()
	secret, err := a.chats.CreateChannel(bob, channels.NewChannel{Name: "secret", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.chats.AddMember(bob, secret.ID, a.helper.ID); err != nil {
		t.Fatal(err)
	}
	plan := a.post(bob, secret.ID, "the secret plan")
	p, _ := identity.PrincipalFrom(a.ada)
	forged := module.SlashContext{Caller: p, Channel: chat.ChannelView{Channel: secret.Channel, Role: chat.RoleMember}}
	got, ok, err := a.commands().Run(a.ada, forged, module.SlashRun{Name: "summarize", Arguments: "1d"})
	if err != nil || !ok || got.Problem != string(chat.ProblemNoAccess) || got.AnswerID != (uuid.UUID{}) {
		t.Errorf("a channel ada cannot read: %+v, %v, %v", got, ok, err)
	}
	got, _, err = a.run(a.ada, a.general, module.SlashRun{Name: "ask", Arguments: "What is the plan?", ThreadRootID: plan.ID})
	if err != nil || got.Problem != string(chat.ProblemNoAccess) {
		t.Errorf("a thread of another channel: %+v, %v", got, err)
	}
	if calls := a.writer.Calls(); len(calls) != 0 || len(a.runs.All()) != 0 {
		t.Errorf("calls %+v, runs %+v", calls, a.runs.All())
	}
}

// The caller's own enabled assistant answers (the default they marked,
// else the oldest), else the organization's default; without either, and
// in an encrypted conversation, there are no commands.
func TestWhoAnswersACommand(t *testing.T) {
	a := newCommands(t)
	a.post(a.ada, a.general, "hello")
	answerer := func(ctx context.Context) uuid.UUID {
		t.Helper()
		got, ok, err := a.run(ctx, a.general, module.SlashRun{Name: "catchup"})
		if err != nil || (ok && got.AssistantID == uuid.UUID{}) {
			t.Fatalf("%+v, %v, %v", got, ok, err)
		}
		return got.AssistantID
	}
	if list, err := a.commands().Commands(a.ada, a.at(a.ada, a.general)); err != nil || len(list) != 0 {
		t.Errorf("without a default: %+v, %v", list, err)
	}
	if got := answerer(a.ada); got != (uuid.UUID{}) {
		t.Errorf("without a default answered by %v", got)
	}
	a.markDefault(a.admin, a.helper.ID, true)
	first := a.create(a.ada, assistant.OwnerMe, "First")
	second := a.create(a.ada, assistant.OwnerMe, "Second")
	bob, _ := a.bob()
	if got := answerer(a.ada); got != first.ID {
		t.Errorf("the oldest own one: %v", got)
	}
	a.markDefault(a.ada, second.ID, true)
	if got := answerer(a.ada); got != second.ID {
		t.Errorf("the marked one: %v", got)
	}
	if got := answerer(bob); got != a.helper.ID {
		t.Errorf("someone without their own: %v", got)
	}
	if _, err := a.service.SetDisabled(a.ada, second.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := answerer(a.ada); got != first.ID {
		t.Errorf("the marked one disabled: %v", got)
	}
	list, _ := a.commands().Commands(a.ada, a.at(a.ada, a.general))
	if len(list) != 4 || !slices.Equal([]string{list[0].Name, list[1].Name, list[2].Name, list[3].Name}, []string{"catchup", "summarize", "ask", "decisions"}) {
		t.Errorf("menu %+v", list)
	}
	a.chatStore.SetEncrypted(a.general)
	if list, _ := a.commands().Commands(a.ada, a.at(a.ada, a.general)); len(list) != 0 {
		t.Errorf("in an encrypted channel: %+v", list)
	}
}

// Arguments are checked before anything is read; nothing to read and the
// hourly limit each answer with a problem and no further model call.
func TestCommandArgumentsAndProblems(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	for _, run := range []module.SlashRun{
		{Name: "summarize"}, {Name: "summarize", Arguments: "31d"}, {Name: "summarize", Arguments: "721h"},
		{Name: "summarize", Arguments: "2w"}, {Name: "ask"},
	} {
		if _, ok, err := a.run(a.ada, a.general, run); !ok || !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("/%s %q: %v, %v", run.Name, run.Arguments, ok, err)
		}
	}
	problem := func(run module.SlashRun) string {
		t.Helper()
		got, _, err := a.run(a.ada, a.general, run)
		if err != nil {
			t.Fatal(err)
		}
		return got.Problem
	}
	if got := problem(module.SlashRun{Name: "summarize", Arguments: "today"}); got != "empty" {
		t.Errorf("nothing to read: %q", got)
	}
	a.post(a.ada, a.general, "hello")
	a.limits.PerPersonPerHour = 1
	if got := problem(module.SlashRun{Name: "summarize", Arguments: "720h"}); got != "" {
		t.Errorf("the first run: %q", got)
	}
	if got := problem(module.SlashRun{Name: "ask", Arguments: "Anything new?"}); got != string(chat.ProblemRateLimited) {
		t.Errorf("over the hourly limit: %q", got)
	}
	if calls, runs := a.writer.Calls(), a.runs.All(); len(calls) != 1 || len(runs) != 1 {
		t.Errorf("calls %d, runs %d", len(calls), len(runs))
	}
}

// A call that runs past RunTimeout ends its answer as timedOut, keeping
// what it wrote, and is recorded, since it was paid for.
func TestACommandStopsAtItsTimeout(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "hello")
	a.limits.RunTimeout = time.Nanosecond
	got, _, err := a.run(a.ada, a.general, module.SlashRun{Name: "catchup"})
	answer, _ := a.answerOf(a.ada, got)
	if err != nil || got.Problem != "" || answer.State != chat.AnswerFailed || answer.Problem != chat.ProblemTimedOut {
		t.Errorf("%+v, %+v, %v", got, answer, err)
	}
	if runs := a.runs.All(); len(runs) != 1 || runs[0].State != chat.AnswerFailed || runs[0].Problem != chat.ProblemTimedOut {
		t.Errorf("runs %+v", runs)
	}
}

// Commands and answers to mentions share the work role's slots: with
// all of the caller's taken, a command's job waits (ErrBusy) as an
// answer's does, calls no model, and answers once a slot is free.
func TestCommandsShareTheSlotsOfAnswers(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "hello")
	a.slots, a.hold = admission.NewSlots(4, 2, nil), true
	var held []func()
	for range 2 {
		release, ok, _ := a.slots.TryAcquire(t.Context(), a.adaID)
		if !ok {
			t.Fatal("no slot")
		}
		held = append(held, release)
	}
	got, _, err := a.run(a.ada, a.general, module.SlashRun{Name: "catchup"})
	if err != nil || got.Problem != "" {
		t.Fatalf("%+v, %v", got, err)
	}
	if err := a.commandWorker().Answer(t.Context(), got.AnswerID); !errors.Is(err, runs.ErrBusy) {
		t.Errorf("a command while her slots are taken: %v", err)
	}
	j := a.ask(mention(a.helper.ID), uuid.UUID{})
	if err := a.answerer().Answer(t.Context(), j); !errors.Is(err, runs.ErrBusy) {
		t.Errorf("an answer while her slots are taken: %v", err)
	}
	if calls := a.writer.Calls(); len(calls) != 0 {
		t.Errorf("%d calls", len(calls))
	}
	held[0]()
	if err := a.commandWorker().Answer(t.Context(), got.AnswerID); err != nil {
		t.Fatal(err)
	}
	if answer, err := a.answerOf(a.ada, got); err != nil || answer.State != chat.AnswerDone {
		t.Errorf("once a slot is free: %+v, %v", answer, err)
	}
}

// A channel whose assistant mode is off keeps commands away from AI
// providers: the menu lacks them, and running one is refused with off
// before anything is read or called.
func TestCommandsAreOffWhereTheAssistantModeIsOff(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	set := chat.AssistantSetting{Mode: chat.AssistantOff}
	if _, err := a.chats.UpdateChannel(a.admin, a.general, channels.ChannelChange{Assistant: &set}); err != nil {
		t.Fatal(err)
	}
	if menu, err := a.commands().Commands(a.ada, a.at(a.ada, a.general)); err != nil || len(menu) != 0 {
		t.Errorf("menu %+v, %v", menu, err)
	}
	got, ok, err := a.run(a.ada, a.general, module.SlashRun{Name: "ask", Arguments: "When?"})
	if err != nil || !ok || got.Problem != "off" || got.Markdown != "" || len(a.writer.Calls()) != 0 || a.runs.Starts != 0 {
		t.Errorf("%+v, %v, %v; %d calls", got, ok, err, len(a.writer.Calls()))
	}
}

// A slash command is offered the person's modules' tools, as an
// answer is, under a grant the api writes for its caller alone,
// whose private answer it is; it reads their calendar as them. Bob, who
// has no calendar, gets none and the model is told where he connects it.
// /decisions and a translation get none.
func TestASlashCommandReadsTheCallersOwnData(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	cal := &calendarTools{person: a.adaID}
	a.modules = cal
	bob, bobID := a.bob()
	a.post(bob, a.general, "Can we meet Tuesday?")
	afternoon := map[string]any{"from": "2026-12-01T12:00:00Z", "to": "2026-12-01T18:00:00Z"}
	a.writer.Rounds = []assistanttest.Round{
		loading("calendar_free_busy"), {Calls: []runs.ToolCall{dispatching("1", "calendar_free_busy", afternoon)}},
	}
	got, _, err := a.run(a.ada, a.general, module.SlashRun{Name: "ask", Arguments: "Am I free Tuesday?"})
	if err != nil || got.Problem != "" {
		t.Fatalf("%+v %v", got, err)
	}
	run, _ := a.runs.Recorded(got.AnswerID)
	g := run.ToolGrant
	if !commandGrant(g, a.adaID) || g.AssistantID != a.helper.ID {
		t.Fatalf("grant %+v", run.ToolGrant)
	}
	calls := a.writer.Calls()
	// A slash command loads its tools on demand as an answer does.
	if len(calls) != 3 || offersTool(calls[0], "calendar_free_busy") || !sameTools(t, calls) || !strings.Contains(calls[0].System, "calendar_*") {
		t.Fatalf("calls %+v", calls)
	}
	if len(cal.called) != 1 || cal.called[0].PersonID != a.adaID || cal.called[0].RunID != got.AnswerID {
		t.Errorf("the calendar was read for %+v", cal.called)
	}
	a.writer.Rounds = nil
	if _, _, err := a.run(bob, a.general, module.SlashRun{Name: "summarize", Arguments: "1d"}); err != nil {
		t.Fatal(err)
	}
	calls = a.writer.Calls()
	if last := calls[len(calls)-1]; slices.ContainsFunc(last.Tools, func(s runs.ToolSpec) bool { return s.Name == "calendar_free_busy" }) ||
		!strings.Contains(last.System, "they have not connected an Acme account with their calendar; they connect one under Settings → Connectors") {
		t.Errorf("Bob's /summarize: %+v", last)
	}
	for _, r := range a.runs.All() {
		if r.RequestedBy == bobID && (r.ToolGrant == nil || r.ToolGrant.RequestedBy != bobID) {
			t.Errorf("Bob's run %+v", r.ToolGrant)
		}
	}
	got, _, err = a.run(a.ada, a.general, module.SlashRun{Name: "decisions"})
	if run, _ := a.runs.Recorded(got.AnswerID); err != nil || run.ToolGrant != nil {
		t.Errorf("/decisions was granted %+v, %v", run.ToolGrant, err)
	}
}
