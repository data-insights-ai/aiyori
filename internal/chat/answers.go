// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
)

// AnswerState is where an assistant's answer to a mention is: its job
// waits (queued), the model's text streams into it (writing), it waits
// for the person it is for to confirm a tool call (waiting), or it is
// closed (done, failed). An ordinary message has none.
type AnswerState string

// The states of an answer.
const (
	AnswerQueued  AnswerState = "queued"
	AnswerWriting AnswerState = "writing"
	AnswerWaiting AnswerState = "waiting"
	AnswerDone    AnswerState = "done"
	AnswerFailed  AnswerState = "failed"
)

// AnswerProblem says why an answer failed or was cut off; the web app
// shows a translated text for each.
type AnswerProblem string

// The problems of an answer.
const (
	// ProblemDisabled: the assistant is disabled.
	ProblemDisabled AnswerProblem = "disabled"
	// ProblemNoOrganizationKey, ProblemNoChannelKey, ProblemNoPersonalKey:
	// the billing policy names that key to pay, and none is in place.
	ProblemNoOrganizationKey AnswerProblem = "noOrganizationKey"
	ProblemNoChannelKey      AnswerProblem = "noChannelKey"
	ProblemNoPersonalKey     AnswerProblem = "noPersonalKey"
	// ProblemWrongProvider: the side that pays has keys, but none of the
	// provider of the assistant's model.
	ProblemWrongProvider AnswerProblem = "wrongProvider"
	// ProblemOrganizationLimit, ProblemChannelLimit, ProblemPersonalLimit:
	// the paying key's monthly limit is used up.
	ProblemOrganizationLimit AnswerProblem = "organizationLimit"
	ProblemChannelLimit      AnswerProblem = "channelLimit"
	ProblemPersonalLimit     AnswerProblem = "personalLimit"
	// ProblemPersonLimit: the person who asked used up their own monthly
	// limit on the organization's key.
	ProblemPersonLimit AnswerProblem = "personLimit"
	// ProblemUnpriced: a limit applies and the model has no known price,
	// so its cost cannot be counted.
	ProblemUnpriced AnswerProblem = "unpriced"
	// ProblemKeyRejected: the provider refused the key or its quota.
	ProblemKeyRejected AnswerProblem = "keyRejected"
	// ProblemUnavailable: the provider was busy or unreachable after retries.
	ProblemUnavailable AnswerProblem = "unavailable"
	// ProblemTimedOut: the run took longer than its time limit.
	ProblemTimedOut AnswerProblem = "timedOut"
	// ProblemCutOff: the answer reached its token limit (state done).
	ProblemCutOff AnswerProblem = "cutOff"
	// ProblemNoAccess: the assistant may no longer read or write there.
	ProblemNoAccess AnswerProblem = "noAccess"
	// ProblemRateLimited: the person who asked started too many runs in
	// the last hour.
	ProblemRateLimited AnswerProblem = "rateLimited"
	// ProblemNotConfirmed: the person did not answer the confirmation of a
	// tool call in time (AI_CONFIRMATION_TTL).
	ProblemNotConfirmed AnswerProblem = "notConfirmed"
	// ProblemCanceled: the person it is for, or someone who manages the
	// conversation, canceled it (StopAnswer), or someone canceled the
	// long job of a connector the answer showed.
	ProblemCanceled AnswerProblem = "canceled"
	// ProblemTakenOver: the person it is for, or someone who manages the
	// conversation, took the work over (StopAnswer): the run stopped and
	// its steps, text and files stay on the answer for them.
	ProblemTakenOver AnswerProblem = "takenOver"
	// ProblemKeptPrivate: the person it is for kept it to themself after
	// reviewing it (state done): it read their own data where others read
	// (Answer.HeldFor), and they did not post it.
	ProblemKeptPrivate AnswerProblem = "keptPrivate"
	// ProblemAgentUnreachable: the agent could not be reached: its module
	// is switched off, or the chain of agents that asked it is too deep
	// (ADR 0040). The message that asked posts all the same.
	ProblemAgentUnreachable AnswerProblem = "agentUnreachable"
	// ProblemFailed: anything else.
	ProblemFailed AnswerProblem = "failed"
)

// Waiting is what a waiting answer waits for: the person it is for to
// confirm a tool call or answer the assistant's question
// (confirmation), a sandbox to run a skill's script, or the person it is
// for to review an answer held for them (review).
type Waiting string

// What an answer waits for.
const (
	WaitingConfirmation Waiting = "confirmation"
	WaitingSandbox      Waiting = "sandbox"
	WaitingReview       Waiting = "review"
)

// Answer is the state of an assistant's reply to a mention; the zero
// Answer is an ordinary message.
type Answer struct {
	State   AnswerState
	Problem AnswerProblem
	// WaitingFor is what a waiting answer waits for; Place is a queued
	// sandbox run's place, 1 for the next, zero once it runs.
	WaitingFor Waiting
	Place      int
	// For is the person whose mention opened the answer; it is set when
	// the answer opens and kept (Store.SetAnswer changes the state only).
	For uuid.UUID
	// To is the message whose asking opened the answer, kept like For; a
	// message asks each assistant once (Store.InsertMessage refuses a
	// second answer with ErrAnsweredOnce).
	To uuid.UUID
	// EventRule is the event rule that opened the answer (WakeEventRule),
	// kept like For; zero for any other.
	EventRule uuid.UUID
	// WorkflowRun is the workflow run the answer is an effect of, kept like
	// For: its assistant step opened it (WakeWorkflow), or it posted the
	// message To. A message a run posted, no answer, names that run here
	// too. Zero for any other.
	WorkflowRun uuid.UUID
	// HeldFor is the person the answer is held for: its run read their
	// own data where others read, so its text is theirs to post or keep
	// (HoldAnswer, ReleaseAnswer). Only the api sets and clears it, and
	// the database refuses the work role a text for a held answer.
	HeldFor uuid.UUID
	// Steps are what its run went through, newest last, the last one the
	// current (StepAnswer); ClosedAt is when it closed, zero while open;
	// StoppedBy is who canceled it or took it over (StopAnswer). The
	// store keeps them apart from SetAnswer, which writes only ClosedAt.
	Steps     []AnswerStep
	ClosedAt  time.Time
	StoppedBy uuid.UUID
}

// Open reports whether the answer is still to be written: queued,
// writing, or waiting for the person to confirm. The sweep of answers
// left open takes only queued and writing ones (StaleAnswers).
func (a Answer) Open() bool {
	return a.State == AnswerQueued || a.State == AnswerWriting || a.State == AnswerWaiting
}

// AnswerJob is what the assistant module needs to answer one message: the
// reply it writes into, the message that asked the assistant, and who
// wrote that message. Chat enqueues it in the transaction of the message
// (Store.EnqueueAnswer), or of the observer's choice to answer it
// (ObserveAnswer). Asked says how the message asked, which decides who
// pays (docs/explanation/assistants.md#who-pays).
type AnswerJob struct {
	ReplyID      uuid.UUID
	MessageID    uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	AssistantID  uuid.UUID
	RequestedBy  uuid.UUID
	// KeyID is the API key RequestedBy asked with, zero for a browser
	// session or when no person asked: what the run does for them it does
	// with no more than that key may, and not once it is revoked (ADR 0009).
	KeyID uuid.UUID
	Asked Asking
	// Confirmation is the decided tool call a job of the assistant module
	// resumes the answer after; zero for the job chat enqueues.
	Confirmation uuid.UUID
	// Wake is what an answer no message asked for does (WakeAssistant);
	// nil for an answer to a message.
	Wake *wakes.Wake
	// AgentDepth is the run's place in a chain of agents
	// (MaxAgentDepth): the asking message's, the wake's, or, for a job that
	// resumes, the one the run stored with its confirmation or script.
	AgentDepth int
	// Run is the workflow run that posted the message that asked
	// (NewMessage.Run), zero for any other: the api's grant of the run's
	// tools keeps it, so the queued job does not.
	Run WorkflowRun
}

// mayWrite checks that the caller is enabled and may still write in the
// reply's channel: as a member, or as an agent that is no member into its
// open invocation's reply alone (Access.Writes, ADR 0040).
func (s *Service) mayWrite(ctx context.Context, replyID uuid.UUID) error {
	_, a, err := s.readMessage(ctx, replyID)
	if err != nil {
		return err
	}
	active, err := s.accounts.ActiveOf(ctx, []uuid.UUID{a.Caller.UserID})
	if err != nil {
		return fmt.Errorf("look up the author: %w", err)
	}
	if !a.Writes(replyID) || len(active) == 0 {
		return ErrForbidden
	}
	if err := Writable(a.Channel); err != nil {
		return err
	}
	// An assistant taken off an announcement channel's posters stops
	// writing its open answers there too.
	return s.mayAct(ctx, a, ActPost)
}

// AnswerStep is one step of an answer's run, as its thread shows it: when,
// and either the assistant's own words of what it does (its tool
// report_progress) or the tool it used.
type AnswerStep struct {
	At   time.Time `json:"at"`
	Text string    `json:"text,omitempty"`
	Tool string    `json:"tool,omitempty"`
	// Rule is the always-allow rule that let the tool run without asking
	// (docs/explanation/trust-rules.md), To where the call sent; a receipt the person can revoke
	// the rule from.
	Rule uuid.UUID `json:"rule,omitzero"`
	To   string    `json:"to,omitempty"`
}

// The bounds of an answer's steps: how many it keeps (the newest) and how
// long a step's text may be.
const (
	MaxAnswerSteps = 50
	MaxStepText    = 200
)

// AssistantMode is what assistants do in a channel (docs/explanation/assistants.md#who-pays).
type AssistantMode string

// The modes. A new channel, and every direct or encrypted conversation,
// answers mentions.
const (
	// AssistantOff: no assistant answers here, not even when mentioned.
	AssistantOff AssistantMode = "off"
	// AssistantMention: an assistant answers when a message names it.
	AssistantMention AssistantMode = "mention"
	// AssistantObserve: mentions are answered, and the channel's observer
	// reads every new message of a person and may react or answer an open
	// question (ObserveJob).
	AssistantObserve AssistantMode = "observe"
)

// AssistantSetting is a channel's assistant mode and, in observe mode,
// the assistant that observes.
type AssistantSetting struct {
	Mode       AssistantMode
	ObserverID uuid.UUID
}

// ObserveJob is a new message for the observer of its channel to read: it
// decides whether to react or answer (internal/modules/assistant). Chat enqueues
// it in the transaction of the message (Store.EnqueueObserve). DecisionID
// names the run of the decision, so a job that runs again records one.
type ObserveJob struct {
	DecisionID   uuid.UUID
	MessageID    uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	AssistantID  uuid.UUID
	AuthorID     uuid.UUID
}

// MaxAssistantMentions is how many assistants one message asks at most;
// further mentions start no run, so one message cannot fan out its cost.
const MaxAssistantMentions = 3

// NotAskedReason says why a new message did not ask an assistant its text
// names.
type NotAskedReason string

// The reasons a message did not ask an assistant.
const (
	// NotAskedNotMember: the assistant is not a member of the conversation.
	NotAskedNotMember NotAskedReason = "notMember"
	// NotAskedDisabled: the assistant is disabled.
	NotAskedDisabled NotAskedReason = "disabled"
	// NotAskedLimit: the message already asked MaxAssistantMentions others.
	NotAskedLimit NotAskedReason = "limit"
	// NotAskedOff: the channel's assistant mode is off.
	NotAskedOff NotAskedReason = "off"
	// NotAskedNotPoster: the channel is an announcement channel and the
	// assistant is none of its posters.
	NotAskedNotPoster NotAskedReason = "notPoster"
)

// NotAsked is an assistant a new message names but did not ask, and why,
// for one the author may see and bring in (answers.Asker.ToAnswer). Addable says
// whether the author may add it to this conversation now, and then ask
// it again (Ask). Only the author learns of it, from Post: a mention of an
// assistant they could have asked is never ignored without a word.
type NotAsked struct {
	AssistantID uuid.UUID
	Reason      NotAskedReason
	Addable     bool
}

// Asking is how a message asked an assistant to answer it.
type Asking string

// The ways a message asks an assistant.
const (
	// AskedByMention: its text names the assistant.
	AskedByMention Asking = "mention"
	// AskedByDirect: it is written in a direct conversation of one person
	// with the assistant (docs/explanation/assistants.md#who-pays: the person's own use).
	AskedByDirect Asking = "direct"
	// AskedByObserver: the channel's observer read it and chose to answer.
	AskedByObserver Asking = "observe"
	// AskedByEventRule: an event rule of the channel matched what happened
	// there (WakeEventRule); no person asked.
	AskedByEventRule Asking = "eventRule"
	// AskedByWorkflow: a workflow's assistant step runs it (WakeWorkflow),
	// for the workflow's owner; no person waits on it.
	AskedByWorkflow Asking = "workflow"
)

// Unasked reports whether no person asked: the observer chose to answer,
// an event rule or a workflow started the run. Such a run writes nothing
// but its answer and asks nobody to confirm, so it sets nothing off later.
func (a Asking) Unasked() bool {
	return a == AskedByObserver || a == AskedByEventRule || a == AskedByWorkflow
}

// ErrAnsweredOnce: the assistant answers the message already, or did; a
// message asks each assistant once. It is a conflict (409).
var ErrAnsweredOnce = fmt.Errorf("%w: agentId: it has an answer to this message already", ErrConflict)

// PauseReason says why a channel's observer paused.
type PauseReason string

// The reasons of a pause.
const (
	// PauseCap: the channel reached its decisions or answers of the hour.
	PauseCap PauseReason = "cap"
	// PauseSpendingLimit: billing refused a call at a monthly limit.
	PauseSpendingLimit PauseReason = "spendingLimit"
	// PauseBilling: billing refused a call for another reason: no key, a
	// key of another provider, or an unpriced model under a limit.
	PauseBilling PauseReason = "billing"
)

// ObservePause is a pause of a channel's observer: until when, and why.
type ObservePause struct {
	Until  time.Time
	Reason PauseReason
	// RefusedAt is, for a pause for billing, when billing refused the call
	// it is for (the charge's time). PauseObserving compares it with the
	// channel's last lift, so a refusal a lift overtook pauses no more;
	// it is not stored.
	RefusedAt time.Time
}

// Paused reports whether the pause still holds at t.
func (p ObservePause) Paused(t time.Time) bool { return p.Until.After(t) }

// ShowsMore is nil when the assistant author may show more on its answer
// m (a step, a file, a form): it is open, not deleted, and not held for
// its person (ErrAnswerHeld), as everyone reads those; ErrAnswerClosed
// otherwise.
func (m Message) ShowsMore(author uuid.UUID) error {
	if m.AuthorID != author || !m.Answer.Open() || m.Deleted() {
		return ErrAnswerClosed
	}
	if m.Answer.HeldFor != (uuid.UUID{}) {
		return ErrAnswerHeld
	}
	return nil
}
