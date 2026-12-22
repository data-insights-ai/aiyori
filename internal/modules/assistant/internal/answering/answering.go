// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/reading"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools/searching"
)

// Answerer answers mentions: a job of the queue hands it each one
// (internal/modules/assistant/internal/answering/jobs). It reads the
// conversation (reading) and writes its answer as the assistant, through
// the chat service, so the assistant's own permissions bound both. The
// model may call the run's tools (toolset), each call through the hooks
// of the run (Rounds); a call a hook asks the person to confirm makes the
// answer wait (waiting.go).
type Answerer struct {
	turn   TurnPorts
	spend  SpendPorts
	waits  WaitPorts
	tools  *toolset
	reader *reading.Reader
	limits runs.Limits
	log    *slog.Logger
	now    func() time.Time
}

// AnswererPorts are the ports an Answerer works on, by what they serve.
type AnswererPorts struct {
	Turn  TurnPorts
	Tools ToolPorts
	Spend SpendPorts
	Waits WaitPorts
	// Log takes what a run misses and goes on without; nil discards it.
	Log *slog.Logger
	Now func() time.Time // the clock, time.Now when nil
}

// TurnPorts run a turn: the assistant's settings and account, the model,
// the conversation it reads and the answer it writes, who asked, and the
// run's record and audit.
type TurnPorts struct {
	Store    assistant.Store
	Runs     runs.Runs
	Accounts assistant.Accounts
	Models   assistant.Models
	Writer   runs.Writer
	Chat     runs.Conversations
	People   runs.Directory
	// Summaries keep the summaries of conversations over their budget; nil
	// keeps none, so each such answer summarizes again (tests).
	Summaries summaries.Summaries
	// Callers rebuild who asked with the key they asked with, and a
	// task's owner to read its channel as.
	Callers runs.Callers
	Audit   assistant.Audit // records each answer and skill it reads; nil records none
}

// ToolPorts are what a run's tools act through and the rules their calls
// pass; each nil offers none of what it serves.
type ToolPorts struct {
	// Hooks run on every tool call; nil runs none (tests). TrustUses count
	// a run's calls trust rules let run, for their rate caps (docs/explanation/trust-rules.md);
	// nil counts none (tests).
	Hooks     runs.Hooks
	TrustUses func(run uuid.UUID) runs.TrustUses
	// Skills are the approved skills a run reads, SkillProposals its
	// proposals.
	Skills         runs.Skills
	SkillProposals runs.SkillProposals
	// Connectors are the remote MCP servers a run may call; ModuleTools
	// the modules' own tools offered in answers (Drive).
	Connectors  runs.Connectors
	ModuleTools tools.ModuleTools
	// Reminders reminds the person who asked, Later sets follow-ups, tasks
	// and long jobs, and LongJobs queues the long jobs of connectors to
	// follow.
	Reminders tools.Reminders
	Later     tools.Later
	LongJobs  runs.LongJobQueue
	// Memory is the channels' record and the owners' notes, which a run
	// also remembers (reading).
	Memory tools.Memory
	// Polls posts the polls of create_poll.
	Polls tools.Polls
	// Browser is the browser's sandbox; a zero one offers no browser.
	Browser runs.Browser
	// Workspace reaches the conversations' workspaces, Command is what a
	// command needs, Fetcher and Searcher read the web (docs/explanation/agent-tools.md#the-workspace).
	Workspace tools.Workspace
	Command   runs.Resources
	Fetcher   tools.WebFetcher
	Searcher  tools.WebSearcher
	// Search is the workspace search an answer may use (search_workspace),
	// Questions embeds its questions (nil searches by words alone);
	// Handbook answers questions about Aiyori (search_handbook).
	Search    runs.Searcher
	Questions searching.Questions
	Handbook  searching.Handbook
	// On says whether an admin left a part of the outside work on
	// (assistant.Switches); nil leaves every one on (tests).
	On func(part string) bool
}

// SpendPorts are who pays a run, how many run at once and where its cost
// is logged.
type SpendPorts struct {
	Billing runs.Billing
	// Spent adds a run's cost to the invocation of its reply (the
	// invocations module, ADR 0040); nil logs none (tests).
	Spent func(ctx context.Context, reply uuid.UUID, cost float64) error
	// Slots bound the calls at once, shared with the other kind of run;
	// nil gives this one its own, unbounded (tests).
	Slots *admission.Slots
}

// WaitPorts keep what an answer waits for and what stops it.
type WaitPorts struct {
	// Confirmations keep the calls that wait for the person; nil makes
	// a hook that asks for one refuse the call.
	Confirmations runs.Confirmations
	// Progress keeps how far each run got until it is over; nil has a job
	// that runs again start anew (tests).
	Progress progress.Store
	// SandboxRuns queue skills' scripts and browsers within Sandbox; nil
	// offers neither.
	SandboxRuns sandbox.SandboxRuns
	Sandbox     sandbox.SandboxLimits
	// Stops let a stopped answer end its model call at once; nil leaves it
	// to stop at its next write.
	Stops *admission.Stops
	// Held keeps the text of an answer the api held for its person
	// (heldText); nil fails such an answer.
	Held HeldAnswers
}

// NewAnswerer returns an Answerer on its ports within limits.
func NewAnswerer(p AnswererPorts, limits runs.Limits) *Answerer {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Turn.Audit == nil {
		p.Turn.Audit = assistant.NoAudit{}
	}
	if p.Tools.Hooks == nil {
		p.Tools.Hooks = runs.NoHooks{}
	}
	if p.Turn.Summaries == nil {
		p.Turn.Summaries = summaries.NoSummaries{}
	}
	p.Spend.Slots = admission.SlotsOr(p.Spend.Slots, limits)
	a := &Answerer{turn: p.Turn, spend: p.Spend, waits: p.Waits, limits: limits, now: p.Now, log: assistant.LogOr(p.Log)}
	t, w := p.Turn, p.Waits
	a.reader = &reading.Reader{
		Chat: t.Chat, Accounts: t.Accounts, People: t.People, Summaries: t.Summaries, Memory: p.Tools.Memory, Callers: t.Callers,
		Writer: t.Writer, ActsLater: p.Tools.Later != nil, Limits: limits, Now: p.Now,
	}
	kit := tools.NewKit(tools.KitPorts{
		Chat: t.Chat, People: t.People, Accounts: t.Accounts, Skills: p.Tools.Skills, SkillProposals: p.Tools.SkillProposals, Connectors: p.Tools.Connectors,
		Reminders: p.Tools.Reminders, Later: p.Tools.Later, Memory: p.Tools.Memory, Polls: p.Tools.Polls, LongJobs: p.Tools.LongJobs, Confirmations: w.Confirmations,
		SandboxRuns: w.SandboxRuns, Sandbox: w.Sandbox, Browser: p.Tools.Browser, Workspace: p.Tools.Workspace, Command: p.Tools.Command,
		Fetcher: p.Tools.Fetcher, Searcher: p.Tools.Searcher, Search: p.Tools.Search,
		Limits: limits, Now: p.Now, Roster: a.reader.Roster, CloseQuietly: a.closeQuietly,
	})
	a.reader.Frames = kit
	a.tools = &toolset{
		ToolPorts: p.Tools, kit: kit, chat: t.Chat, callers: t.Callers, writer: t.Writer,
		confirmations: w.Confirmations, audit: t.Audit, log: a.log,
	}
	return a
}

// Timeout is the longest a job of the Answerer runs (runs.Limits.AnswerTime).
func (a *Answerer) Timeout() time.Duration { return a.limits.AnswerTime() }

// Answer writes the answer of job j. An answer that is closed already is
// left as it is, so a job that runs again answers once. ErrBusy says the
// person who asked, or the observed channel, has too many runs going; the
// job tries later. Other errors are the infrastructure's, for the job to
// retry.
func (a *Answerer) Answer(ctx context.Context, j chat.AnswerJob) error {
	trigger, payer := runs.TriggerOf(j)
	run := runs.Run{
		ID: j.ReplyID, AssistantID: j.AssistantID, ChannelID: j.ChannelID, MessageID: j.MessageID, RequestedBy: j.RequestedBy,
		Trigger: trigger, Payer: payer, State: chat.AnswerWriting, StartedAt: a.now(),
	}
	slot, perHour := a.limitsOf(j, &run)
	release, ok, err := a.spend.Slots.TryAcquire(ctx, slot)
	if err != nil {
		return err
	}
	if !ok {
		return runs.ErrBusy
	}
	defer release()
	ctx = assistant.AsAssistant(ctx, j.AssistantID)
	resume, open, err := a.open(ctx, j)
	if err != nil || !open {
		return err
	}
	if err := runs.AskerDoing(ctx, a.turn.Callers, j, identity.ScopeChatRead); errors.Is(err, runs.ErrAskerGone) || errors.Is(err, identity.ErrForbidden) {
		return errors.Join(a.closeQuietly(ctx, j.ReplyID, Failed(chat.ProblemNoAccess).Answer), a.forget(ctx, j))
	} else if err != nil {
		return err
	}
	started, err := a.turn.Runs.StartRun(ctx, run, perHour)
	if err != nil {
		return err
	}
	if !started {
		return a.closeQuietly(ctx, j.ReplyID, Failed(chat.ProblemRateLimited).Answer)
	}
	if resume != nil {
		// What an attempt before used that its run does not hold yet.
		run.Usage = resume.progress.Usage
	}
	out := a.answer(ctx, j, run, resume)
	out.Usage = run.Usage.Plus(out.Usage)
	if errors.Is(ctx.Err(), context.Canceled) {
		return a.interrupted(context.WithoutCancel(ctx), run, out)
	}
	// What it used is recorded and the answer closed although the job's
	// time ran out.
	ctx = context.WithoutCancel(ctx)
	if err := a.finish(ctx, run, out); err != nil || trigger != runs.TriggerObserveReply {
		return err
	}
	// An observer whose answer billing refused pauses, as for a decision.
	return a.pauseForBilling(ctx, j.ChannelID, out.Answer.Problem, run.StartedAt)
}

// Abandon closes the answer of a job that will not run again, so its
// thread shows that it failed.
func (a *Answerer) Abandon(ctx context.Context, j chat.AnswerJob) error {
	ctx = assistant.AsAssistant(ctx, j.AssistantID)
	err := a.turn.Chat.WriteAnswer(ctx, j.ReplyID, "", Failed(chat.ProblemFailed).Answer)
	if err != nil && !errors.Is(err, chat.ErrAnswerClosed) && !errors.Is(err, chat.ErrNotFound) {
		return err
	}
	return a.forget(ctx, j)
}

// open reports whether the answer still waits to be written. One the
// assistant can no longer read is closed with noAccess; a decision whose
// answer is closed drops its kept rounds. Whether a job
// resumes a waiting answer, or one whose run asked for a confirmation, is
// resumable's (waiting.go).
func (a *Answerer) open(ctx context.Context, j chat.AnswerJob) (*resumption, bool, error) {
	reply, err := a.turn.Chat.Message(ctx, j.ReplyID)
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return nil, false, errors.Join(a.closeQuietly(ctx, j.ReplyID, Failed(chat.ProblemNoAccess).Answer), a.dropTurns(ctx, j), a.forget(ctx, j))
	case err != nil:
		return nil, false, err
	case !reply.Answer.Open() || reply.Deleted():
		return nil, false, errors.Join(a.dropTurns(ctx, j), a.forget(ctx, j))
	case a.waits.Confirmations == nil && reply.Answer.State == chat.AnswerWaiting:
		return nil, false, nil
	}
	if a.waits.Confirmations != nil {
		resume, run, err := a.resumable(ctx, j, reply)
		if err != nil || !run || resume != nil {
			return resume, run, err
		}
	}
	// No decision to go on after: after what an attempt before kept.
	resume, err := a.goingOn(ctx, j.ReplyID)
	return resume, err == nil, err
}

func (a *Answerer) closeQuietly(ctx context.Context, replyID uuid.UUID, answer chat.Answer) error {
	err := a.turn.Chat.WriteAnswer(ctx, replyID, "", answer)
	if errors.Is(err, chat.ErrAnswerClosed) {
		return nil
	}
	return err
}

// answer runs the model for j, unless the assistant cannot answer: then
// the outcome says why (disabled, no access, no key or limit that lets it).
// The tools are those the run's hooks offer.
func (a *Answerer) answer(ctx context.Context, j chat.AnswerJob, run runs.Run, resume *resumption) RunOutcome {
	settings, problem, err := a.ready(ctx, j.AssistantID)
	if err != nil || problem != "" {
		return Failed(cmp.Or(problem, chat.ProblemFailed))
	}
	limit := reading.Budget(a.turn.Models.Catalog(), a.limits, settings.Provider, settings.Model)
	m, direct, err := a.reader.Readable(ctx, j, limit)
	switch {
	case chat.Unreadable(err), errors.Is(err, chat.ErrEncrypted):
		// An encrypted conversation is never sent to a model (ADR 0006).
		return Failed(chat.ProblemNoAccess)
	case err != nil:
		return Failed(chat.ProblemFailed)
	}
	model, _ := a.turn.Models.Catalog().Model(settings.Provider, settings.Model)
	charge, problem, err := a.spend.Billing.Charge(ctx, runs.Bill{
		Trigger: runs.BilledAs(run), ChannelID: cmp.Or(run.BilledChannelID, run.ChannelID), Direct: direct,
		PersonID: run.RequestedBy, Provider: settings.Provider, Priced: model.Priced, At: run.StartedAt,
		Personal: run.Trigger == runs.TriggerWorkflow && run.Payer == runs.PayerPersonal,
	})
	if err != nil {
		return Failed(chat.ProblemFailed)
	}
	if problem != "" {
		out := Failed(problem)
		out.payer = charge.Payer
		return out
	}
	run.Payer = charge.Payer
	out := a.compose(ctx, j, run, settings, charge, m, limit, resume)
	out.charge, out.payer, out.provider, out.version = &charge, charge.Payer, settings.Provider, settings.Version
	return out
}

// ready returns the assistant's settings, or the problem that keeps it
// from answering: it is disabled.
func (a *Answerer) ready(ctx context.Context, id uuid.UUID) (assistant.Settings, chat.AnswerProblem, error) {
	account, err := a.turn.Accounts.AssistantAccount(ctx, id)
	if err != nil {
		return assistant.Settings{}, "", err
	}
	if account.Disabled {
		return assistant.Settings{}, chat.ProblemDisabled, nil
	}
	settings, err := a.turn.Store.Settings(ctx, id)
	return settings, "", err
}

// uses are run's counts of the calls trust rules let run; nil without
// TrustUses.
func (p ToolPorts) uses(run uuid.UUID) runs.TrustUses {
	if p.TrustUses == nil {
		return nil
	}
	return p.TrustUses(run)
}

// limitsOf is the slot run holds and its runs of the hour, and sets who
// requested it and what started it where no person asked. An observer's
// answer holds a slot of its channel and counts in its channel's answers
// an hour, which Observe checked before it opened the answer.
func (a *Answerer) limitsOf(j chat.AnswerJob, run *runs.Run) (uuid.UUID, int) {
	switch run.Trigger {
	case runs.TriggerObserveReply:
		run.RequestedBy = j.AssistantID
		return j.ChannelID, a.limits.ObserveAnswersPerHour
	case runs.TriggerEventRule:
		// No person asked either: the channel's rules share its slots and
		// its runs of the hour.
		run.RequestedBy, run.EventRuleID = j.AssistantID, j.Wake.ItemID
		return j.ChannelID, a.limits.EventRuleRunsPerHour
	case runs.TriggerWorkflow:
		// For the workflow's owner, who requested it, within their own runs
		// of the hour; the channel that pays it, the workflow's wherever the
		// step answers, holds its slot and counts it in its event rules' runs
		// of the hour (docs/explanation/workflows.md, "Billing").
		// A step no person asked (a workspace workflow's, as its own
		// account in each channel) counts in no person's hour.
		run.WorkflowRunID, run.BilledChannelID = j.Wake.ItemID, j.Wake.BilledChannelID
		if j.Wake.Personal {
			// A person's own workflow's step has no channel: it counts in
			// its person's own runs of the hour, as their direct question.
			return j.RequestedBy, a.limits.PerPersonPerHour
		}
		if !j.Wake.Unowned {
			run.PersonPerHour = a.limits.PerPersonPerHour
		}
		return j.Wake.BilledChannelID, a.limits.EventRuleRunsPerHour
	}
	return j.RequestedBy, a.limits.PerPersonPerHour
}
