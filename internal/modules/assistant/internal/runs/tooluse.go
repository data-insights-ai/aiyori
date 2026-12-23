// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// ToolSpec is a tool as the model is offered it: its name, what it does
// and the JSON schema of its input.
type ToolSpec struct {
	Name        string
	Description string
	Schema      map[string]any
	// Deferred keeps the definition out of the model's context until a
	// tool result references it (ToolResult.References): the provider's own
	// tool search (Call.ToolSearch).
	Deferred bool
}

// ToolCall is the model's call of a tool. ID is unique in the answer and
// starts with the provider's (Owned). Signature is the provider's token
// that goes back with the result (Gemini's thought signature).
type ToolCall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Input     map[string]any `json:"input,omitempty"`
	Signature string         `json:"signature,omitempty"`
}

// ToolResult answers the call CallID: the text the model sees, after the
// hooks, or why the call did not run.
type ToolResult struct {
	CallID  string `json:"callId"`
	Content string `json:"content"`
	IsError bool   `json:"isError,omitzero"`
	// Read is what a module's tool read (a Drive file), kept with the
	// turn so a resumed run names it too; the model is not sent it.
	Read []module.ToolSource `json:"read,omitempty"`
	// Images go with the result to a model that takes them (read_file on
	// an image). They are not kept with the turn: a resumed run reads the
	// result's text alone, which names the file.
	Images []Image `json:"-"`
	// References name deferred tools the provider loads for the model from
	// this result on (find_tools with Call.ToolSearch). They are kept with
	// the turn: a resumed run has what it found (tools.Loaded).
	References []string `json:"references,omitempty"`
	// RunNote is what the run itself writes of a result with References:
	// the tools' names and its notes, never a connector's words. It goes
	// beside the references, outside the tool result, where the provider
	// takes no text with them (clients/llm).
	RunNote string `json:"runNote,omitempty"`
}

// Image is an image a tool result shows the model.
type Image struct {
	MediaType string
	Data      []byte
}

// Turn is one round of tool use after the prompt: what the model wrote
// and called, then the results of those calls.
type Turn struct {
	Text    string       `json:"text,omitzero"`
	Calls   []ToolCall   `json:"calls"`
	Results []ToolResult `json:"results"`
	// JudgeStreak is how many calls the judge denied in a row up to the
	// end of this turn, so three in an answer stop its rules across a
	// confirmation (docs/explanation/trust-rules.md).
	JudgeStreak int `json:"judgeStreak,omitzero"`
}

// CallOf is the one call of t that id names; false when none or several
// do. The model chooses the ids, so a result is tied to a call only by an
// id no other call of its round has (RepeatsID).
func (t Turn) CallOf(id string) (ToolCall, bool) {
	var out ToolCall
	n := 0
	for _, c := range t.Calls {
		if c.ID == id {
			out, n = c, n+1
		}
	}
	return out, n == 1
}

// RepeatsID says two of calls have the same id.
func RepeatsID(calls []ToolCall) bool {
	seen := map[string]bool{}
	for _, c := range calls {
		if seen[c.ID] {
			return true
		}
		seen[c.ID] = true
	}
	return false
}

// Hooks are the rules every tool call of a run passes, before the call
// and after it (docs/explanation/agent-tools.md); internal/modules/assistant/internal/hooks answers it.
type Hooks interface {
	// Chain returns the hooks bound to the run's scopes, the
	// organization's first.
	Chain(ctx context.Context, s RunScope) (Chain, error)
}

// RunScope is what a run's hooks are bound to: the organization always,
// the assistant, and the channel of a channel run or the person of a
// personal run (docs/explanation/agent-tools.md: the trigger decides).
type RunScope struct {
	AssistantID uuid.UUID
	// ChannelID is set for a mention, PersonID for a direct conversation.
	ChannelID uuid.UUID
	PersonID  uuid.UUID
	// AskerID is the person who asked, in a mention too: their trust
	// rules hold wherever they ask (docs/explanation/trust-rules.md); zero for a run nobody asked.
	AskerID uuid.UUID
	// Guests says a guest is in the run's conversation (docs/explanation/guests.md): the run
	// then offers only the connectors bound to that channel, signed in with
	// the channel's own connection, never the organization's.
	Guests bool
	// AgentDepth is how many A2A hops led to the run
	// (chat.AnswerJob.AgentDepth): zero for a person's message. A run at
	// MaxAgentDepth hands nothing to another agent.
	AgentDepth int
	// Limited says the assistant's owner limited which connectors it may
	// use to the catalog entries of Connectors (assistant.ConnectorLimit):
	// the run is offered no other one's tools and calls none.
	Limited    bool
	Connectors []uuid.UUID
}

// MaxAgentDepth bounds a chain of agents through Aiyori: an A2A request
// that declares more hops is refused, and a run this deep is offered no
// outside agent, so agents that call each other back stop. A call out
// declares the run's depth plus one.
const MaxAgentDepth = chat.MaxAgentDepth

// Chain runs the hooks of one run on its tool calls.
type Chain interface {
	// Offers reports whether a tool is offered at all: no active hook
	// refuses it whatever its target.
	Offers(tool string) bool
	// Request runs the request phase on a call: its mutators by
	// priority, then its validators.
	Request(c HookCall) Verdict
	// Response runs the response phase on a result's texts (each
	// message's, before the result is encoded): its validators, then its
	// mutators by priority. It returns what the model sees.
	Response(c HookCall, texts []string) ([]string, []Applied)
	// Gate is the active request rules on tool as data, for a worker that
	// applies them where the chain cannot run.
	Gate(tool string) Gate
	// Levels are the trust levels a person may choose for call within the
	// organization's caps (docs/explanation/trust-rules.md).
	Levels(call HookCall) []Level
	// Unattended reports whether a trust rule may let tool run in a run
	// nobody waits on (a level-target rule marked "also unattended").
	Unattended(tool string) bool
	// Current is the chain under the trust policy as stored now (docs/explanation/trust-rules.md).
	Current(ctx context.Context) (Chain, error)
}

// HookCall is a tool call as hooks see it: the tool, what it acts on,
// whether it writes, and whether the person confirmed it. Targets are
// canonical (messages/<id> of the parsed id, and each destination as
// kind:value); a hook matches when it matches any of them, so a rule on a
// thread's first message covers reading the thread through a reply.
type HookCall struct {
	Tool    string
	Targets []string
	Writes  bool
	// Asks says the call asks the person by default (a writing tool, a
	// page the person did not name, a command with internet): a trust rule
	// lifts it (docs/explanation/trust-rules.md).
	Asks bool
	// Outbound says the call's input leaves Aiyori; Tainted that the
	// answer read a tool result before it. Both together ask, unless a
	// trust rule lifts it past the countermeasures.
	Outbound bool
	Tainted  bool
	// Opaque says the call sends out what no destination shows (a command
	// with internet): a broad rule lifts it only past the judge, tainted or
	// not. Payload says its destination carries data of its own (a URL
	// with a path or a query): a target rule lifts it, once tainted, only
	// past the judge (docs/explanation/trust-rules.md).
	Opaque, Payload bool
	// Destinations are where the call sends, Guards the guarded actions it
	// is (module.Guard), Group its tool group for the organization's caps.
	Destinations []Destination
	Guards       []string
	Group        string
	// ChannelID is the run's conversation, for a rule of that
	// conversation; Unattended says nobody waits on the run to ask.
	ChannelID  uuid.UUID
	Unattended bool
	Confirmed  bool
	// Confirm asks the person whatever the rules say: no trust rule lifts
	// it (a module tool's AssistantTool.Confirm, such as schedule_task).
	Confirm bool
}

// Outcome is what the request phase decided.
type Outcome string

// The outcomes of a request phase.
const (
	// OutcomePass: the call runs.
	OutcomePass Outcome = "pass"
	// OutcomeDeny: a validator failed with severity error.
	OutcomeDeny Outcome = "deny"
	// OutcomeConfirm: a hook asks the person to confirm first.
	OutcomeConfirm Outcome = "confirm"
)

// Verdict is the request phase's outcome, the hook that decided it, and
// every hook that applied.
type Verdict struct {
	Outcome Outcome
	Hook    uuid.UUID
	Applied []Applied
	// Trust is the rule that lifted the question with OutcomePass; Ask why
	// it asks with OutcomeConfirm. Cleared says the chain found that the
	// call needs no question (docs/explanation/trust-rules.md): without it a call that asks by
	// default, sends out after a result or is a guarded action asks, so a
	// chain that knows nothing of trust (NoHooks) lifts nothing.
	Trust   *Trusted
	Ask     Ask
	Cleared bool
}

// Applied is a hook that matched a call and what it did; the audit log
// records it.
type Applied struct {
	HookID   uuid.UUID
	Decision string
}

// ConfirmationUpdated is the event that one of a person's confirmations
// changed, on their user:<id>: notify's one event of what waits for a
// person, on which the browser refetches listProposals.
const ConfirmationUpdated = waiting.EventChanged

// ConfirmationState is where a confirmation is.
type ConfirmationState string

// The states of a confirmation.
const (
	ConfirmationPending   ConfirmationState = "pending"
	ConfirmationConfirmed ConfirmationState = "confirmed"
	ConfirmationRefused   ConfirmationState = "refused"
	// ConfirmationExpired: nobody answered in time, or the answer it
	// was for went on without it.
	ConfirmationExpired ConfirmationState = "expired"
)

// ConfirmationKind is who decides a confirmation: the person who asked,
// or the sandbox run of the call, which decides it once it ended.
type ConfirmationKind string

// The kinds of confirmation.
const (
	ConfirmationPerson  ConfirmationKind = "person"
	ConfirmationSandbox ConfirmationKind = "sandbox"
)

// Confirmation is a tool call that waits for the person who asked, or
// for its sandbox run (Kind): the answer's job, the call, what it acts
// on and the hook that asked (none for a sandbox). Turns
// are the rounds before it, the last with the calls that ran before this
// one, so the resumed answer knows what already ran.
type Confirmation struct {
	ID     uuid.UUID
	Kind   ConfirmationKind
	Job    chat.AnswerJob
	Call   ToolCall
	Turns  []Turn
	Target string
	HookID uuid.UUID
	State  ConfirmationState
	// Ask is why it asks and what the card offers (docs/explanation/trust-rules.md).
	Ask Ask
	// ReadsChannel: the person is also asked whether the call's script may
	// read the run's channel through a key made for its run;
	// ReadGranted: they said yes to that.
	ReadsChannel bool
	ReadGranted  bool
	// Answer is the person's answer to a question the assistant asked
	// (ask_person), set when they decide it.
	Answer string
	// ConfirmedBy is who said yes, as the api's decision wrote it, which
	// the work role cannot: zero until a person confirmed. The api runs a
	// module tool's call that needs a yes only on one (hooks.Service.Spend).
	ConfirmedBy uuid.UUID
	CreatedAt   time.Time
	ExpiresAt   time.Time
	DecidedAt   *time.Time
	// ResumedBy names the job that took the decided call to resume the
	// answer, once; empty until one did.
	ResumedBy Resumer
}

// Resumer is the job that resumes an answer after its decision: the
// decision's own, or the answer's job run again when the answer could
// not be made to wait.
type Resumer string

// The jobs that resume an answer.
const (
	ResumedByDecision Resumer = "decision"
	ResumedByRetry    Resumer = "retry"
)

// Confirmations keeps the confirmations of the work role's answers;
// internal/modules/assistant/internal/postgres implements it. Deciding one is serve's
// (internal/modules/assistant/internal/hooks).
type Confirmations interface {
	// Ask stores c as pending in place of a pending one of the same
	// reply, and tells the person it is for.
	Ask(ctx context.Context, c Confirmation) error
	// Latest returns the newest confirmation of a reply; ErrNotFound when
	// there is none.
	Latest(ctx context.Context, replyID uuid.UUID) (Confirmation, error)
	// Take marks a decided confirmation taken by job to resume its answer,
	// and drops the rounds it kept; false when another job took it
	// already. It is the one way to resume, so a decided call runs once.
	Take(ctx context.Context, id uuid.UUID, by Resumer, at time.Time) (bool, error)
	// Expire marks a pending confirmation expired, drops the rounds it
	// kept, and reports whether it was pending.
	Expire(ctx context.Context, id uuid.UUID, at time.Time) (bool, error)
	// Expired returns up to limit pending confirmations whose time ended
	// before t, oldest first.
	Expired(ctx context.Context, t time.Time, limit int) ([]Confirmation, error)
	// Prune deletes the confirmations decided or expired that were asked
	// before, and drops the rounds of those decided before decidedBefore.
	Prune(ctx context.Context, before, decidedBefore time.Time) error
}

// HookScopeOf is what the hooks of j's run are bound to: a mention is the
// channel side's, a direct conversation the person's (docs/explanation/agent-tools.md).
func HookScopeOf(j chat.AnswerJob) RunScope {
	s := RunScope{AssistantID: j.AssistantID}
	// A workflow's step runs for its owner, whose trust rules marked "also
	// unattended" hold there (docs/explanation/workflows.md, "Autonomy").
	if !j.Asked.Unasked() || j.Asked == chat.AskedByWorkflow {
		s.AskerID = j.RequestedBy
	}
	if j.Asked == chat.AskedByDirect {
		s.PersonID = j.RequestedBy
	} else {
		s.ChannelID = j.ChannelID
	}
	return s
}

// The tools of long work in a thread (V2-10): report_progress shows on the
// answer what the run does now, ask_person asks the person who asked a
// question and waits for the answer like a confirmation.
const (
	ProgressTool = "report_progress"
	AskTool      = "ask_person"
)

// MaxAskQuestion bounds a question the model asks, MaxReply the person's
// answer (assistant.confirmations.answer).
const (
	MaxAskQuestion = 1000
	MaxReply       = 4000
)

// Hash names the call as a person saw it waiting for them: SHA-256 of its
// tool and input in a fixed encoding. Deciding a confirmation echoes it,
// so a call changed after it was shown is not what the yes approves.
func (c ToolCall) Hash() string {
	b, err := json.Marshal(struct {
		Name  string         `json:"name"`
		Input map[string]any `json:"input"`
	}{c.Name, c.Input}, json.Deterministic(true))
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
