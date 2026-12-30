// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
)

// AssistantTools is one module's tools for the built-in assistants
// (Provides.AssistantTools): what an assistant reads in the asking
// person's name at an outside service the module connects (their
// calendar), beyond the module's operations. The assistant module lists
// and calls them in the api (Core.AssistantTools), which holds the
// secrets they need; its work role reaches them through the api's
// internal port. The module declares the MCP task tool of the same name,
// which calls its operation, on the same AssistantTool (Module.MCPTools).
type AssistantTools interface {
	// Tools lists the tools the person's assistant is offered now: those
	// of what they connected, and for a group they did not connect, that
	// they did not (ToolOffer.Missing). With an error it returns what it
	// still offers, and as MissingFailed only the groups it tried to serve
	// this run and could not: never one that does not apply here.
	Tools(ctx context.Context, at AssistantToolContext) (ToolOffer, error)
	// Call runs the tool name with input in the person's name; the result
	// is the text the model reads and what it read. ErrUnknownTool for a name the source
	// does not have.
	Call(ctx context.Context, at AssistantToolContext, name string, input jsontext.Value) (ToolResult, error)
}

// AssistantToolContext is the run a tool is listed or called for: the
// person who asked, the assistant that answers and the conversation.
type AssistantToolContext struct {
	// RunID is the assistant's run that calls; the api checks the rest
	// against it. A module's tools need not read it.
	RunID       uuid.UUID `json:"runId"`
	PersonID    uuid.UUID `json:"personId"`
	AssistantID uuid.UUID `json:"assistantId"`
	ChannelID   uuid.UUID `json:"channelId,omitzero"`
	// KeyID is the API key the person asked with, zero for a session;
	// a tool that acts as them acts within it.
	KeyID uuid.UUID `json:"keyId,omitzero"`
	// Unattended is a run nobody waits on (a wake, a command), which a
	// tool that sets up what acts later is not offered.
	Unattended bool `json:"unattended,omitzero"`
	// Private says the person alone reads the answer (their direct
	// conversation with the assistant, a draft for them). Without it others
	// may: a tool whose answer is not held says nothing there of what the
	// person has or may reach.
	Private bool `json:"private,omitzero"`
	// NoAnswer is a run that answers in no conversation (a channel's
	// upkeep): RunID names no message.
	NoAnswer bool `json:"noAnswer,omitzero"`
	// WorkflowID and RunDepth are the workflow's run the assistant answers a
	// step or a message of, zero for none: what a tool changes says it came from there.
	WorkflowID uuid.UUID `json:"workflowId,omitzero"`
	RunDepth   int       `json:"runDepth,omitzero"`
	// Material is what the run read and was given, as it says itself, with a
	// call of a tool that TakesMaterial: a source trusts only what it reads again.
	Material []foreign.Material `json:"material,omitzero"`
}

// The groups of the modules' tools (AssistantTool.Group): what they read,
// whichever provider serves it, which the run tells the model it misses
// (MissingTools) and an organization's caps name. Each reads the asking
// person's own data, so a call in a shared conversation holds the answer
// for them. The module that provides a group's tools words it for the
// model (ToolGroup).
const (
	// ToolGroupCalendar reads the asking person's calendar.
	ToolGroupCalendar = "calendar"
	// ToolGroupDrive searches and reads the asking person's files.
	ToolGroupDrive = "drive"
	// ToolGroupMail searches and reads the asking person's own mail.
	ToolGroupMail = "mail"
	// ToolGroupDocuments reads and edits the asking person's documents,
	// spreadsheets and presentations.
	ToolGroupDocuments = "documents"
)

// AssistantTool is one tool a module offers.
type AssistantTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Schema is the JSON Schema of the tool's input.
	Schema map[string]any `json:"schema"`
	// Needs is the scope the API key that asked for the run must hold
	// (the module's operation's tag), empty for none.
	Needs string `json:"needs,omitempty"`
	// Confirm asks the person before every call, whatever the rules say:
	// no trust rule lifts it (runs.HookCall.Confirm), as for a tool that
	// sets up what acts later in their name.
	Confirm bool `json:"confirm,omitempty"`
	// ChannelInputs name the inputs that hold a channel's id (or <#id>):
	// a call's targets name each, beside the run's own conversation, so a
	// rule of a channel matches it.
	ChannelInputs []string `json:"channelInputs,omitempty"`
	// Writes says it changes something in the person's account (an
	// event, a file, a mail): a call asks the person to confirm first,
	// unless an organization rule lets it run without asking (the hook
	// action trust, docs/explanation/trust-rules.md).
	Writes bool `json:"writes,omitempty"`
	// Inside says it reads and changes what the conversation itself holds (its
	// documents), as the assistant, nothing of the asking person's own: the
	// answer is not held for them and no call asks them, as for the
	// assistant's built-in tools there. It is offered from the first round and
	// in a workflow's step, and its source decides whether a change is in
	// effect or waits for a person. Rules that deny or ask still hold.
	Inside bool `json:"inside,omitempty"`
	// Drafts says it stores a draft only the asking person sees, which runs,
	// sends and calls nothing until they accept it in the web app
	// (propose_workflow): that is the yes, so no call asks them. The answer
	// is not held, so it says nothing of theirs unless the run is Private. Its source gets the run's
	// Material, to mark in the draft what came from no person. Rules that
	// deny or ask still hold.
	Drafts bool `json:"drafts,omitempty"`
	// Judged says it writes, as the assistant, in another conversation than
	// the run's, and its source judges that against the run's Material.
	Judged bool `json:"judged,omitempty"`
	// Sends says its input may reach people besides the person (a mail's
	// recipients, an event's attendees, a file or document others may
	// share or open): after any tool result in the same answer it asks the
	// person unless a trust rule lifts it past the countermeasures, as what
	// the model read may steer it to send that on (docs/explanation/trust-rules.md).
	Sends bool `json:"sends,omitempty"`
	// GuardWhen names boolean inputs that, set, make the call a guarded
	// action, which asks the person under every personal rule (docs/explanation/trust-rules.md):
	// sheets_edit's formulas, which fetch URLs. Guards are the guarded
	// actions every call of the tool is.
	GuardWhen map[string]Guard `json:"guardWhen,omitempty"`
	Guards    []Guard          `json:"guards,omitempty"`
	// Destinations name the inputs that say where a call sends (a mail's
	// recipients, an event's attendees, a folder), which trust rules and
	// the destination check match (docs/explanation/trust-rules.md).
	Destinations []ToolDestination `json:"destinations,omitempty"`
	// Group is what it reads (the person's calendar, files, documents or
	// mail). Every assistant is offered it wherever a
	// person asks while its source offers it (for the person's own data,
	// what they connected): their direct message, a mention, a draft
	// revision. What it reads
	// goes into an answer the conversation reads, so the answer names
	// every source (ToolResult.Read), and in a shared conversation each
	// call runs only once the asking person said yes to it, which the api records and checks.
	Group string `json:"group"`
	// Accounts are the person's accounts it may use (its input "account"),
	// which the run's index lists; empty where it takes none.
	Accounts []string `json:"accounts,omitempty"`
	// Connector is the catalog entry of the built-in connector it belongs
	// to (Google), which an assistant's owner may limit it from; zero for
	// a tool no connector serves.
	Connector uuid.UUID `json:"connector,omitzero"`
}

// OwnData says a call reads or changes the asking person's own data: the
// answer is then held for them in a shared conversation, and a write asks
// them first.
func (t AssistantTool) OwnData() bool { return !t.Inside && !t.Drafts }

// TakesMaterial says a call carries what the run read (Material).
func (t AssistantTool) TakesMaterial() bool { return t.Inside || t.Drafts || t.Judged }

// ToolResult is a tool's result: the text the model reads, and what the
// tool read at the outside service (a file, a mail or a calendar with its
// link), which an answer always names.
type ToolResult struct {
	Text string       `json:"text,omitempty"`
	Read []ToolSource `json:"read,omitempty"`
}

// ToolSource is one thing a tool read: its name and where it is.
type ToolSource struct {
	Name string `json:"name"`
	Link string `json:"link"`
}

// ErrUnknownTool answers a call of a tool the source does not have.
var ErrUnknownTool = errors.New("module: no such assistant tool")

// ToolProblem is a tool's refusal the model may read: the input it must
// change or what the person must do first, never a secret. The api passes
// on only these; any other error is logged and the model reads that the
// tool failed.
type ToolProblem struct{ Err error }

func (e *ToolProblem) Error() string { return e.Err.Error() }

func (e *ToolProblem) Unwrap() error { return e.Err }

// ToolOffer is what a source offers a run: its tools, and per group it
// leaves out what the asking person could change, so the model tells
// them rather than claim it has no such tool, in the words of the groups
// it provides. It names only the asking person's own state, never
// another's.
type ToolOffer struct {
	Tools   []AssistantTool `json:"tools"`
	Missing []MissingTools  `json:"missing,omitempty"`
	Groups  []ToolGroup     `json:"groups,omitempty"`
}

// ToolGroup is how the module that provides tools of a group (their
// AssistantTool.Group) at a connector words it for the model, so the
// generic assistant names no provider.
type ToolGroup struct {
	Name string `json:"name"`
	// Connector is the catalog entry it is provided at, as on the tools
	// (AssistantTool.Connector); zero where the source does not know it.
	Connector uuid.UUID `json:"connector,omitzero"`
	// Does says what the tools do, naming their provider and tools:
	// "Searching, reading and changing the person's Google Drive (drive_*)".
	Does string `json:"does"`
	// NotConnected is why the group is missing until the person connects
	// it, and where they do (MissingNotConnected).
	NotConnected string `json:"notConnected"`
	// Disabled is why it is missing while the organization has not set
	// its provider up or turned it off, and who turns it on
	// (MissingDisabled).
	Disabled string `json:"disabled"`
}

// GroupOf is the words of the group name at connector among groups: the
// ones provided there, else the first of that name; false for none.
func GroupOf(groups []ToolGroup, name string, connector uuid.UUID) (ToolGroup, bool) {
	var first *ToolGroup
	for i, g := range groups {
		if g.Name != name {
			continue
		}
		if g.Connector == connector {
			return g, true
		}
		if first == nil {
			first = &groups[i]
		}
	}
	if first == nil {
		return ToolGroup{}, false
	}
	return *first, true
}

// MissingTools is a group of tools a run is not offered, and why.
type MissingTools struct {
	Group  string        `json:"group"`
	Reason MissingReason `json:"reason"`
	// Scope is the scope the asking key lacks (MissingScope).
	Scope string `json:"scope,omitempty"`
	// Connector is the catalog entry the group belongs to, as for
	// AssistantTool.Connector.
	Connector uuid.UUID `json:"connector,omitzero"`
}

// MissingReason is why a run misses a group of tools.
type MissingReason string

// The reasons a source or the api gives.
const (
	// MissingNotConnected: the person has connected no account that
	// grants what the group reads.
	MissingNotConnected MissingReason = "notConnected"
	// MissingDisabled: an admin turned the connector the group belongs to
	// off for the organization.
	MissingDisabled MissingReason = "disabled"
	// MissingFailed: the source failed now.
	MissingFailed MissingReason = "failed"
	// MissingScope: the API key the person asked with lacks Scope.
	MissingScope MissingReason = "scope"
	// MissingRestricted: the assistant's owner limited it to other
	// connectors (docs/explanation/connectors.md).
	MissingRestricted MissingReason = "restricted"
)

// AssistantToolSources are several sources as one: a module's parts, or
// every module's. Tools lists each source's, the first of a name only;
// Call calls the first source that has the tool.
type AssistantToolSources []AssistantTools

// Tools implements AssistantTools. A source that fails takes only its
// own tools out, with what it says it misses; the others are offered,
// and the errors are joined for the caller to log.
func (s AssistantToolSources) Tools(ctx context.Context, at AssistantToolContext) (ToolOffer, error) {
	var out ToolOffer
	var errs []error
	for _, src := range s {
		offer, err := src.Tools(ctx, at)
		if err != nil {
			errs = append(errs, err)
		}
		for _, t := range offer.Tools {
			if !slices.ContainsFunc(out.Tools, func(o AssistantTool) bool { return o.Name == t.Name }) {
				out.Tools = append(out.Tools, t)
			}
		}
		out.Missing = append(out.Missing, offer.Missing...)
		out.Groups = append(out.Groups, offer.Groups...)
	}
	return out, errors.Join(errs...)
}

// Failed is what a source that tried to serve group and could not
// returns: the group missing as failed, and err for the caller to log.
func Failed(group string, err error) (ToolOffer, error) {
	return ToolOffer{Missing: []MissingTools{{Group: group, Reason: MissingFailed}}}, err
}

// Call implements AssistantTools.
func (s AssistantToolSources) Call(ctx context.Context, at AssistantToolContext, name string, input jsontext.Value) (ToolResult, error) {
	for _, src := range s {
		res, err := src.Call(ctx, at, name, input)
		if !errors.Is(err, ErrUnknownTool) {
			return res, err
		}
	}
	return ToolResult{}, ErrUnknownTool
}

// AssistantRecipients is a source whose tools reach people their input
// does not list: a reply goes to its thread's people, a changed event to
// its attendees. Recipients names them for a call of name with input, as
// addresses the tool would send to (lower case), so the assistant's rules
// and checks see them before the call runs (docs/explanation/trust-rules.md). ErrUnknownTool for
// a tool it does not have.
type AssistantRecipients interface {
	Recipients(ctx context.Context, at AssistantToolContext, name string, input jsontext.Value) ([]string, error)
}

// Recipients asks the first source that has the tool whom its call
// reaches; ErrUnknownTool when none does.
func (s AssistantToolSources) Recipients(ctx context.Context, at AssistantToolContext, name string, input jsontext.Value) ([]string, error) {
	for _, src := range s {
		r, ok := src.(AssistantRecipients)
		if !ok {
			continue
		}
		out, err := r.Recipients(ctx, at, name, input)
		if !errors.Is(err, ErrUnknownTool) {
			return out, err
		}
	}
	return nil, ErrUnknownTool
}

// Guard is an action that asks the person even under a rule that allows
// every outbound tool, unless an organization rule names it (docs/explanation/trust-rules.md).
type Guard string

// The guarded actions.
const (
	GuardCredentials Guard = "credentials"
	GuardPublicShare Guard = "publicShare"
	GuardDelete      Guard = "permanentDelete"
	GuardPayment     Guard = "payment"
	GuardFormulas    Guard = "fetchingFormulas"
)

// DestinationKind is what a destination of a tool's call is.
type DestinationKind string

// The kinds of destination.
const (
	// DestinationMail is a mail address (a recipient, an attendee).
	DestinationMail DestinationKind = "mail"
	// DestinationFolder is a folder of the person's files, DestinationFile
	// a file or document.
	DestinationFolder DestinationKind = "folder"
	DestinationFile   DestinationKind = "file"
	// DestinationThread is the mail a reply answers, DestinationEvent an
	// event a change tells its attendees of: their recipients are the
	// thread's or the event's, which the call does not name, so a rule
	// counts them as unknown and outside the organization (docs/explanation/trust-rules.md).
	DestinationThread DestinationKind = "thread"
	DestinationEvent  DestinationKind = "event"
)

// ToolDestination is one input that names where a call sends: a string
// or a list of strings.
type ToolDestination struct {
	Input string          `json:"input"`
	Kind  DestinationKind `json:"kind"`
	// Format is how the module's provider writes the ids of this kind;
	// none for DestinationMail, as an address is one everywhere.
	Format IDFormat `json:"format,omitzero"`
}

// ChannelInput is the channel an input of AssistantTool.ChannelInputs
// names, by its id or as <#id>: the one reading of it, so what a call's
// targets name for the trust rules is what the tool acts on.
func ChannelInput(raw string) (uuid.UUID, error) {
	return uuid.Parse(strings.TrimSuffix(strings.TrimPrefix(raw, "<#"), ">"))
}
