// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"strings"
	"time"
	"uuid"
)

// Level is how far a trust rule lets an assistant act without asking the
// person (docs/explanation/trust-rules.md), from the narrowest to the widest.
type Level string

// The levels a person picks on a confirmation; LevelAsk is no rule.
const (
	LevelAsk          Level = "ask"
	LevelConversation Level = "conversation"
	LevelTarget       Level = "target"
	LevelTool         Level = "tool"
	LevelAll          Level = "all"
)

// Levels are the levels a rule takes, narrowest first.
var Levels = []Level{LevelConversation, LevelTarget, LevelTool, LevelAll}

// Rank orders the levels: ask 1, conversation 2, target 3, tool 4, all 5;
// 0 for none of them.
func (l Level) Rank() int {
	switch l {
	case LevelAsk:
		return 1
	case LevelConversation:
		return 2
	case LevelTarget:
		return 3
	case LevelTool:
		return 4
	case LevelAll:
		return 5
	}
	return 0
}

// Judged says a tainted call to a new destination that a rule of the
// level lifts goes to the judge first: the broad levels. A target rule
// is a list of known destinations.
func (l Level) Judged() bool { return l == LevelConversation || l == LevelTool || l == LevelAll }

// Destination is one place a call sends to: a mail address, a host, a
// Drive folder or file, the thread of a mail it answers, or a search
// query. Known says the destination check found it in the person's own
// words or the thread (docs/explanation/trust-rules.md).
type Destination struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Known bool   `json:"known"`
	// Raw is the value as the call wrote it when it is more than Value (a
	// page's URL for its host), which the check looks for verbatim.
	Raw string `json:"-"`
}

// The kinds of destination besides the modules' (module.DestinationKind).
const (
	DestinationHost  = "host"
	DestinationQuery = "query"
	// DestinationForm is text typed into a page of a host, whose form may
	// send it to any other.
	DestinationForm = "form"
)

// Target is the destination as rules match it: kind:value.
func (d Destination) Target() string { return d.Kind + ":" + d.Value }

// Matchable says rules for a target may name the destination: a thread,
// an event, a form or a query never are.
func (d Destination) Matchable() bool {
	return !d.Unnamed() && d.Kind != DestinationQuery
}

// Unnamed says the destination does not say where the data goes (an
// implicit one, or a page's form): never known.
func (d Destination) Unnamed() bool { return d.Implicit() || d.Kind == DestinationForm }

// Implicit says the destination stands for recipients the call does not
// name (a reply's thread, an event's attendees) and its module could not
// name them before the call: never known, and outside the organization
// for its caps.
func (d Destination) Implicit() bool { return d.Kind == "thread" || d.Kind == "event" }

// Domain is a mail address's or a host's domain, lower case; empty for
// any other destination.
func (d Destination) Domain() string {
	switch d.Kind {
	case "mail":
		_, domain, _ := strings.Cut(d.Value, "@")
		return strings.ToLower(domain)
	case DestinationHost:
		return strings.ToLower(d.Value)
	}
	return ""
}

// The reasons a call asks the person (Ask.Reason).
const (
	// AskDefault: the tool asks by default and no rule lifts it.
	AskDefault = "default"
	// AskAfterResult: the call sends out after a tool result in the
	// answer, and no rule lifts it.
	AskAfterResult = "afterResult"
	// AskRule: a confirm rule asks.
	AskRule = "rule"
	// AskAlways: the call always asks (a question, a script that reads the
	// conversation, a task).
	AskAlways = "always"
	// AskGuard: a guarded action (module.Guard) no organization rule lifts.
	AskGuard = "guard"
	// AskJudge: the judge found the call does not serve the request.
	AskJudge = "judge"
	// AskJudgeStreak: the judge denied three calls in a row in this
	// answer, which asks for every call from then on.
	AskJudgeStreak = "judgeStreak"
	// AskRate: the rule that would lift it reached its rate cap.
	AskRate = "rate"
)

// Ask is why a call waits for the person and what the card offers:
// the levels the organization lets them choose for it, its destinations,
// the tool group, and the judge's reason when it denied.
type Ask struct {
	Reason       string        `json:"reason"`
	JudgeReason  string        `json:"judgeReason,omitzero"`
	Guard        string        `json:"guard,omitzero"`
	Group        string        `json:"group,omitzero"`
	Levels       []Level       `json:"levels,omitempty"`
	Destinations []Destination `json:"destinations,omitempty"`
	// DecidedBy is who let a call run that waits for its sandbox (the
	// person, a trust rule, or empty when nobody was asked), for the audit
	// once it ran: the confirmation it waits with is decided by its end.
	DecidedBy string `json:"decidedBy,omitzero"`
}

// Trusted is the trust rule that lifts a call's question: its rule, its
// level and its rate caps (zero for none), and whether the judge checks
// the call first.
type Trusted struct {
	Hook            uuid.UUID
	Level           Level
	Personal        bool
	CallsPerHour    int
	ExternalPerHour int
	// External is how many of the call's mail recipients are outside the
	// organization's domains.
	External int
	Judge    bool
}

// TrustUses count the calls a trust rule let run, for its rate caps. Only
// the api writes the count (internal/modules/assistant/internal/postgres):
// it counts a module tool's call as it runs it, and the work role's own
// tools through its internal port (moduletools.Client).
type TrustUses interface {
	// UseWithin records a call rule lets run at, with its outside recipients,
	// when the hour before at stays within caps with it; ok false records
	// nothing. Calls under one rule take their turn one after the other,
	// so two at once never both pass the last one left.
	UseWithin(ctx context.Context, rule uuid.UUID, at time.Time, external int, caps Caps) (ok bool, used Caps, err error)
	// Within says the hour before at stays within caps with one more call
	// and its outside recipients, and records nothing: for a call the api
	// counts as it runs it.
	Within(ctx context.Context, rule uuid.UUID, at time.Time, external int, caps Caps) (ok bool, used Caps, err error)
}

// Caps are a rule's calls an hour and their outside recipients.
type Caps struct {
	Calls, External int
}

// The tool groups of the run's own outbound tools, beside the modules'
// (module.ToolGroup*), which the organization's caps on trust rules name.
const (
	GroupWeb        = "web"
	GroupBrowser    = "browser"
	GroupSandbox    = "sandbox"
	GroupConnectors = "connectors"
	GroupSkills     = "skills"
)
