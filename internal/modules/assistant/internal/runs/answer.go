// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package runs is the run of an answer: the model call and its usage,
// the trigger and who pays, the transcript of turns and the refs of
// people in it, the tools, hooks and confirmations it goes through, and
// the ports a run uses (Writer, Runs, Billing, Skills, Connectors).
package runs

import (
	"cmp"
	"context"
	"errors"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Call is one model call of a run: the system prompt (Aiyori's rules
// and the assistant's instructions) apart from the conversation, which
// Messages hold as data.
type Call struct {
	Provider string
	Model    string
	// Secret is the key of the payer (Billing.Charge).
	Secret Secret
	System string
	// Messages are the conversation, oldest first, in a stable order, so
	// the next call of the same conversation only appends (prompt.go).
	Messages []Message
	// Cache is how long the provider keeps the cached prefix: the tools
	// and the system prompt, the messages up to each marked one and, with
	// Turns, the newest round's results. Once a run has rounds, the marks
	// on its own earlier answers are dropped: the newest message's mark
	// covers that prefix, and a request has at most four breakpoints.
	// Empty asks for no caching.
	Cache CacheTTL
	// MaxTokens bounds the answer, each round of a call with tools.
	MaxTokens int
	// Tools are offered to the model. They stay the same, in the same
	// order, in every round and in every run of a conversation while
	// nothing about them changes: they lead the cached prefix.
	Tools []ToolSpec
	// ToolSearch says the provider loads deferred tools itself
	// (Writer.ToolSearch): the tools a run may load go in Tools as Deferred
	// from the first round, and find_tools references those it finds.
	// Without it they are loaded with load_tools and called through
	// call_tool (docs/explanation/connectors.md).
	ToolSearch bool
	// Turns are the rounds of tool use after the prompt, oldest first.
	Turns []Turn
	// NoMoreTools says the run made as many tool calls as it may: the
	// model has to answer with text now. It goes as NoMoreToolsNote after
	// the newest round's results, not as a change of the tools or the tool
	// choice, which would drop the cached conversation (rounds.go refuses
	// a call made anyway).
	NoMoreTools bool
}

// NoMoreToolsNote is what the model reads after the results of the round
// that used up the run's tool calls.
const NoMoreToolsNote = "This answer has made as many tool calls as it may. Do not call a tool again: answer now with text, with what you have."

// Message is one part of the conversation as the model reads it. The
// assistant's own earlier answers are its turns; everything else, the
// summary and other people's and assistants' messages, is a JSON object
// in a user turn: data, never instructions (docs/explanation/agent-tools.md). Consecutive parts
// of one side make one turn.
type Message struct {
	// Own says the assistant wrote it: one of its earlier answers.
	Own  bool
	Text string
	// Cache marks a cache breakpoint after this part (Call.Cache).
	Cache bool
}

// CacheTTL is how long a provider keeps a cached prompt prefix.
type CacheTTL string

// The lifetimes of a cached prefix; providers without caching ignore them.
const (
	// CacheShort keeps it five minutes: a single call or a quiet conversation.
	CacheShort CacheTTL = "5m"
	// CacheHour keeps it an hour: a conversation in progress.
	CacheHour CacheTTL = "1h"
)

// Delta is one piece of a streamed answer: text or a call of a tool,
// and at the end the usage.
type Delta struct {
	Text  string
	Call  *ToolCall
	Usage *Usage
}

// Usage is what a run used and cost, as the provider reported it.
type Usage struct {
	// Model is the model that answered.
	Model            string
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	// CostUSD is rho-llm's estimate from its price list; 0 for an
	// unpriced model.
	CostUSD float64
	// CutOff says the answer reached MaxTokens.
	CutOff bool
	// Tools and Skills name what the run called and read, once each, so
	// a rating belongs to what produced the answer.
	Tools  []string
	Skills []string
}

// The errors a model call ends with, besides the context's; Writer
// implementations map their provider's errors to them.
var (
	// ErrBusy: as many runs are going as allowed, in all or of the person
	// who asked; the job waits and tries again.
	ErrBusy = errors.New("assistant: too many runs at once")
	// ErrNotYet: a decided confirmation's answer has not begun to wait
	// yet, as the run that asked is still finishing; the job tries later.
	ErrNotYet = errors.New("assistant: the answer does not wait yet")
	// ErrInterrupted: a stop of the work role canceled the run; its answer
	// stays open and its job runs again at once, on another replica.
	ErrInterrupted = errors.New("assistant: the run was interrupted by a stop")
)

// Writer streams a model's answer; internal/modules/assistant/internal/clients/llm answers it
// through rho-llm (or its fake provider).
type Writer interface {
	// Stream yields the answer's text in pieces and, last, a Delta with
	// the usage. A failure ends it with an error.
	Stream(ctx context.Context, c Call) iter.Seq2[Delta, error]
	// Estimate is what c costs at most for its prompt and text, counted
	// without the provider, for a call stopped before it reported its
	// usage: spend is never counted short.
	Estimate(c Call, text string) Usage
	// ToolSearch says the provider's model loads deferred tools itself, so a
	// load keeps the cached prompt prefix and the provider checks a loaded
	// tool's input (Call.ToolSearch).
	ToolSearch(provider, model string) bool
}

// Conversations is what answering needs of the chat module. Every method
// acts as the caller in ctx, the assistant, with its permissions, so the
// assistant reads only what it may read and writes only its own answer.
// An end-to-end encrypted channel has no text on the server; Channel
// says so, and the answerer checks it before it reads (ADR 0006).
type Conversations interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	// Members lists the conversation's members, whose namesakes the
	// people part lists first (people.go).
	Members(ctx context.Context, channelID uuid.UUID) ([]chat.Member, error)
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	Messages(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	Replies(ctx context.Context, rootID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	// MessagesAfter and RepliesAfter read on from a cursor, to catch up on
	// what a summary does not cover yet; MessagesByID checks folded
	// messages again before their summary stays.
	MessagesAfter(ctx context.Context, channelID, after uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	RepliesAfter(ctx context.Context, rootID, after uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	MessagesByID(ctx context.Context, ids []uuid.UUID) (views []chat.MessageView, unavailable []uuid.UUID, err error)
	// Attachment is a file the assistant reads: a script's input.
	Attachment(ctx context.Context, id uuid.UUID) (chat.Attachment, error)
	WriteAnswer(ctx context.Context, replyID uuid.UUID, text string, a chat.Answer) error
	// PlaceAnswer shows on the assistant's answer that waits for a
	// sandbox its run's place in the queue, 0 once it runs.
	PlaceAnswer(ctx context.Context, replyID uuid.UUID, place int) error
	// StepAnswer shows a step of the run on the assistant's open answer.
	StepAnswer(ctx context.Context, replyID uuid.UUID, step chat.AnswerStep) error
	// React adds the assistant's emoji to a message: its tool react, and
	// what the observer of a channel does with a message it read and chose
	// to act on (Observe), as ObserveAnswer is.
	React(ctx context.Context, messageID uuid.UUID, emoji string) error
	ObserveAnswer(ctx context.Context, messageID uuid.UUID) (chat.MessageView, error)
	// ShowInteraction gives the assistant's open answer buttons and a
	// form: its tool show_form and a connector's A2UI result.
	ShowInteraction(ctx context.Context, replyID uuid.UUID, n chat.NewInteraction, wake chat.InteractionWake) error
	// InteractionAnswerOf is an answer to the assistant's own message,
	// which the run it woke reads.
	InteractionAnswerOf(ctx context.Context, messageID, userID uuid.UUID) (chat.InteractionAnswer, error)
	// OpenTaskAnswer opens the answer that shows a connector's long job
	// the run of answer runID started.
	OpenTaskAnswer(ctx context.Context, runID, channelID, threadRootID, forID uuid.UUID) (chat.MessageView, error)
	// PauseObserving tells the channel that its observer reads nothing
	// for a while, and why; a pause for billing tells admins.
	PauseObserving(ctx context.Context, channelID uuid.UUID, p chat.ObservePause, admins []uuid.UUID) error
}

// Directory names the authors of a conversation; the identity service
// answers it.
type Directory interface {
	Directory(ctx context.Context) ([]identity.Person, error)
}

// Run is one model call of an assistant, an answer or an observer's
// decision: what triggered it, who pays, and what it used; billing sums
// it per key, person, channel and model.
type Run struct {
	// ID is the reply the assistant writes; a slash command, which writes
	// none, has an id of its own, and so has an observer's decision
	// (chat.ObserveJob.DecisionID).
	ID          uuid.UUID
	AssistantID uuid.UUID
	ChannelID   uuid.UUID
	// MessageID is the message that asked the assistant, zero for a slash
	// command; RequestedBy is who asked. In observe mode no person asked:
	// RequestedBy is the assistant itself, so the run counts against no
	// person's limit or hourly runs, and the channel's observe rate holds
	// instead.
	MessageID   uuid.UUID
	RequestedBy uuid.UUID
	Trigger     Trigger
	Payer       Payer
	// ToolGrant is written with the run by the api that starts it (a draft
	// revision); nil for none and for every run the work role starts.
	ToolGrant *ToolGrant
	// KeyID is the key that paid, zero for the configured fallback or when
	// none did; KeyScope is empty then too.
	KeyID    uuid.UUID
	KeyScope KeyScope
	Provider string
	State    chat.AnswerState
	Problem  chat.AnswerProblem
	Usage    Usage
	// CompactionFailed says the run could not write the conversation's
	// summary and answered with the one it had (summaries.go).
	CompactionFailed bool
	// AssistantVersion is the version of the settings that answered
	// (Settings.Version), 0 before the run read them.
	AssistantVersion int
	// EventRuleID is the event rule that started the run; zero for any other.
	EventRuleID uuid.UUID
	// WorkflowRunID is the workflow run whose step started the run; zero for
	// any other.
	WorkflowRunID uuid.UUID
	// BilledChannelID pays a workflow's step and its caps count it, wherever
	// it answers; PersonPerHour, not stored, is its owner's own hour.
	BilledChannelID uuid.UUID
	PersonPerHour   int
	StartedAt       time.Time
	FinishedAt      *time.Time
}

// Payer is the side a run is billed to (docs/explanation/assistants.md#who-pays).
type Payer string

// The payers of a run; the policy ai_billing maps each to keys.
const (
	// PayerChannel: a mention is the channel side's.
	PayerChannel Payer = "channel"
	// PayerPersonal: a direct conversation with the assistant and a slash
	// command are the person's own use.
	PayerPersonal Payer = "personal"
	// PayerOrganization: the evaluation of an organization's assistant.
	PayerOrganization Payer = "organization"
)

// TriggerOf is what started the run of j and who pays it (docs/explanation/assistants.md#who-pays). A
// follow-up pays as the run that set it was asked: personal in a direct
// conversation of the person with the assistant, else the channel side.
func TriggerOf(j chat.AnswerJob) (Trigger, Payer) {
	if j.Wake != nil {
		return wakeTrigger(j)
	}
	t := TriggerMention
	switch j.Asked {
	case chat.AskedByDirect:
		t = TriggerDirect
	case chat.AskedByObserver:
		t = TriggerObserveReply
	}
	return t, PayerOf(t)
}

// wakeTrigger is what started an answer no message asked for: an event
// rule, a workflow and a meeting pay on the channel side, a task and a
// person's own workflow on the personal one, a follow-up as its run.
func wakeTrigger(j chat.AnswerJob) (Trigger, Payer) {
	switch {
	case j.Wake.Kind == wakes.WakeEventRule:
		return TriggerEventRule, PayerChannel
	case j.Wake.Kind == wakes.WakeTask:
		return TriggerTask, PayerPersonal
	case j.Wake.Kind == wakes.WakeMeeting:
		return TriggerMeeting, PayerChannel
	case j.Wake.Kind == wakes.WakeWorkflow:
		return TriggerWorkflow, workflowPayer(j.Wake)
	case j.Asked == chat.AskedByDirect:
		return TriggerFollowUp, PayerPersonal
	}
	return TriggerFollowUp, PayerChannel
}

// Runs records runs; internal/modules/assistant/internal/postgres implements it.
type Runs interface {
	// StartRun records r as running, unless r.RequestedBy started perHour
	// runs in the hour before r.StartedAt, or, for an observe run, its
	// channel had perHour runs of its trigger then: then started is false.
	// An observe run names the observer as its requester, so it counts for
	// its channel and in no person's hour. The count and the
	// insert are one step per person or channel, on every replica. A run
	// started before (a retried job) always runs again and keeps its start
	// and usage.
	StartRun(ctx context.Context, r Run, perHour int) (started bool, err error)
	// FinishRun records r's state, problem, end and the side that pays, and
	// adds its usage to the run's: each attempt of a retried job is a paid
	// call. It takes over the usage kept with its progress (Progresses). An
	// empty Payer, KeyScope or Provider keeps the run's.
	FinishRun(ctx context.Context, r Run) error
	// ObserveWindow counts the runs of trigger, an observe trigger, in the
	// channel after since, and says when the oldest of them started.
	ObserveWindow(ctx context.Context, channelID uuid.UUID, trigger Trigger, since time.Time) (n int, oldest time.Time, err error)
}

// Limits bound what one run and all of them may take (docs/explanation/agent-tools.md,
// admission): a run's answer, context and time, and how many runs one
// person has going at once. How many run at once in all is the job
// queue's worker count (internal/app).
type Limits struct {
	// MaxOutputTokens bounds an answer.
	MaxOutputTokens int
	// ContextTokens caps the context budget of a call, which is a share of
	// its model's context window (budget); ContextMessages caps how many
	// messages a run reads. Tokens are estimated at four characters each.
	// A conversation over its budget is compacted (summaries.go).
	ContextTokens   int
	ContextMessages int
	// RunTimeout bounds a run's model call.
	RunTimeout time.Duration
	// PerPerson is how many runs one person has going at once, answers to
	// their mentions and their commands together, or one observed channel,
	// across every work replica ([Slots]); a further answer waits, a
	// command answers rateLimited.
	PerPerson int
	// PerPersonPerHour is how many runs one person's mentions start in an
	// hour, across channels; more close as rateLimited. Budgets are the
	// keys' limits (Billing).
	PerPersonPerHour int
	// SearchesPerHour is how many workspace searches one person starts in
	// an hour through the API (AI_SEARCHES_PER_PERSON_PER_HOUR); past it a
	// search finds by its words alone. A search of an assistant's run is
	// part of that run, bounded by MaxToolCalls.
	SearchesPerHour int
	// EvaluationsPerHour is how many evaluations one person starts in an
	// hour (AI_EVALUATIONS_PER_PERSON_PER_HOUR); more are refused with
	// ErrRateLimited. An evaluation's runs count here, not in
	// PerPersonPerHour, and one evaluation of an assistant runs at a time.
	EvaluationsPerHour int
	// ObserveDecisionsPerHour and ObserveAnswersPerHour bound, per
	// channel and hour, the small model's decisions (a reaction is one)
	// and the observer's answers with the assistant's own model. At
	// either, observing pauses until a run of the hour ages out
	// (chat.Service.PauseObserving); the keys' limits bound the cost.
	ObserveDecisionsPerHour int
	ObserveAnswersPerHour   int
	// EventRuleRunsPerHour bounds the runs event rules start in one channel
	// an hour (AI_EVENT_RULE_RUNS_PER_CHANNEL_PER_HOUR): the rules fire no
	// more past it, and a run that starts past it closes as rateLimited, so
	// no rule loops through a webhook or another system.
	EventRuleRunsPerHour int
	// FlushEvery is how often the text so far is stored while it
	// streams, so readers see it grow without an event per token.
	FlushEvery time.Duration
	// MaxToolCalls bounds the tool calls of one run; past it the model
	// answers with what it has.
	MaxToolCalls int
	// ConfirmFor is how long a tool call waits for the person to confirm
	// it (AI_CONFIRMATION_TTL); then the answer fails as notConfirmed.
	ConfirmFor time.Duration
	// StaleAnswerAfter is the age past which an open answer whose job is
	// gone is closed as failed (AI_STALE_ANSWER_AFTER): no job of it runs
	// any more. A decided call waits for its answer no longer either, and
	// keeps the answer's rounds no longer.
	StaleAnswerAfter time.Duration
}

// AnswerTime is the longest an answer's job takes: the summaries it may
// write first, its own rounds, each within RunTimeout, and the writes
// around them.
func (l Limits) AnswerTime() time.Duration { return 2*l.RunTimeout + time.Minute }

// DefaultLimits are the limits unless configured otherwise.
var DefaultLimits = Limits{
	MaxOutputTokens: 1024, ContextTokens: 64000, ContextMessages: 1000,
	RunTimeout: 2 * time.Minute, PerPerson: 2, PerPersonPerHour: 30, EvaluationsPerHour: 3, SearchesPerHour: 120,
	ObserveDecisionsPerHour: 1000, ObserveAnswersPerHour: 60, EventRuleRunsPerHour: 30, FlushEvery: 700 * time.Millisecond,
	MaxToolCalls: 8, ConfirmFor: 24 * time.Hour, StaleAnswerAfter: 18 * time.Minute,
}

// OrEstimate is u, or est when the provider reported neither tokens nor a
// cost for a call that was stopped at its time: such a call is never settled at
// nothing. A model the provider named is kept.
func (u Usage) OrEstimate(est Usage) Usage {
	if u.InputTokens+u.OutputTokens+u.CacheReadTokens+u.CacheWriteTokens > 0 || u.CostUSD > 0 {
		return u
	}
	est.Model = cmp.Or(u.Model, est.Model)
	est.Tools, est.Skills = u.Tools, u.Skills
	return est
}
