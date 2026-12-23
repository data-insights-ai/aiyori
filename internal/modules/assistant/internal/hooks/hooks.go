// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package hooks holds the rule hooks every tool call of an assistant
// passes (docs/explanation/agent-tools.md, after the MCP interceptors proposal SEP-2624): which
// exist at the organization, a channel, a person or an assistant, who
// manages them, how a run's chain of them decides, and the person's
// decision on a call a hook asks them to confirm.
package hooks

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Scope is what a hook is bound to.
type Scope string

// The scopes of a hook; a run passes the organization's, its assistant's
// and its channel's (a mention) or its person's (a direct conversation).
const (
	ScopeOrganization Scope = "organization"
	ScopeChannel      Scope = "channel"
	ScopePerson       Scope = "person"
	ScopeAssistant    Scope = "assistant"
)

// rank orders the scopes in a chain: the organization's hooks first.
var rank = map[Scope]int{ScopeOrganization: 0, ScopeChannel: 1, ScopePerson: 1, ScopeAssistant: 2}

// Action is what a rule hook does.
type Action string

// The rule hooks. allow, deny, confirm and trust are validators of the
// request; redact and cap are mutators of the response.
const (
	// ActionAllow passes only the tools and targets it names (Hook.admits).
	ActionAllow Action = "allow"
	// ActionDeny fails the tools and targets it names.
	ActionDeny Action = "deny"
	// ActionConfirm asks the person who asked to confirm the call first
	// (MCP elicitation, answered in Aiyori).
	ActionConfirm Action = "confirm"
	// ActionRedact replaces what Pattern matches in a result.
	ActionRedact Action = "redact"
	// ActionCap cuts a result to MaxChars characters.
	ActionCap Action = "cap"
	// ActionTrust lets the calls it covers run without asking the person
	// (docs/explanation/trust-rules.md): a person's (always allow) or the organization's (its
	// allowlist), at a level. It lifts no denial, no confirm rule and no
	// call that always asks, and a person's only within the
	// organization's caps (Policy).
	ActionTrust Action = "trust"
)

// Mode says whether a hook acts (active) or is only recorded (audit),
// as SEP-2624's mode.
type Mode string

// The modes of a hook.
const (
	ModeActive Mode = "active"
	ModeAudit  Mode = "audit"
)

// EventToolsCall is the one event hooks take: a tool call.
const EventToolsCall = "tools/call"

// Hook is one rule hook. Tools and Targets match a call's tool and what
// it acts on; empty matches every one, a pattern ending in * every one
// that starts with the rest.
type Hook struct {
	ID    uuid.UUID
	Scope Scope
	// OwnerID is the channel, person or assistant; zero for the
	// organization.
	OwnerID  uuid.UUID
	Name     string
	Action   Action
	Tools    []string
	Targets  []string
	Pattern  string
	MaxChars int
	// Priority orders the mutators: lower first, ties by name.
	Priority int
	Mode     Mode
	// Trust is a trust rule's: its level, what it covers and its caps.
	Trust     Trust
	CreatedBy uuid.UUID
	CreatedAt time.Time
}

// Trust is what a trust rule (ActionTrust) holds besides its tools and
// targets: its level; the conversation of LevelConversation; whether a
// LevelTarget rule holds in runs nobody waits on; the guarded actions an
// organization's rule lifts for its tools; its own rate caps (zero: the
// organization's); and when it ends (nil: never, but by the
// organization's lifetime of personal rules).
type Trust struct {
	Level           runs.Level
	ChannelID       uuid.UUID
	Unattended      bool
	Guards          []string
	CallsPerHour    int
	ExternalPerHour int
	ExpiresAt       *time.Time
}

// Type is the hook's kind in SEP-2624: validation or mutation.
func (h Hook) Type() string {
	if h.Action == ActionRedact || h.Action == ActionCap {
		return "mutation"
	}
	return "validation"
}

// Phase is when the hook runs: on the request or on the response.
func (h Hook) Phase() string {
	if h.Type() == "mutation" {
		return "response"
	}
	return "request"
}

// The bounds of a hook.
const (
	maxName     = 80
	maxPatterns = 20
	maxTool     = 100
	maxTarget   = 300
	maxPattern  = 500
	minCap      = 100
	maxCap      = 100_000
	maxPriority = 1000
	// maxPerScope bounds the hooks of one scope and owner.
	maxPerScope = 50
)

var toolPattern = regexp.MustCompile(`^[A-Za-z0-9_.:/-]*\*?$`)

func invalid(field, want string) error {
	return fmt.Errorf("%w: %s must be %s", assistant.ErrInvalidInput, field, want)
}

// check validates h's rule and fills its defaults.
func (h *Hook) check() error {
	h.Name = strings.TrimSpace(h.Name)
	if n := utf8.RuneCountInString(h.Name); n == 0 || n > maxName {
		return invalid("name", fmt.Sprintf("1 to %d characters", maxName))
	}
	if h.Mode == "" {
		h.Mode = ModeActive
	}
	if h.Mode != ModeActive && h.Mode != ModeAudit {
		return invalid("mode", "active or audit")
	}
	if h.Priority < -maxPriority || h.Priority > maxPriority {
		return invalid("priority", fmt.Sprintf("between %d and %d", -maxPriority, maxPriority))
	}
	if err := patterns("tools", h.Tools, maxTool, toolPattern.MatchString); err != nil {
		return err
	}
	if err := patterns("targets", h.Targets, maxTarget, func(string) bool { return true }); err != nil {
		return err
	}
	if err := h.checkTrust(); err != nil {
		return err
	}
	return h.checkAction()
}

func (h *Hook) checkAction() error {
	switch h.Action {
	case ActionAllow, ActionDeny, ActionConfirm, ActionTrust:
		if h.Pattern != "" || h.MaxChars != 0 {
			return invalid("pattern and maxChars", "absent for allow, deny, confirm and trust")
		}
	case ActionRedact:
		if h.Pattern == "" || utf8.RuneCountInString(h.Pattern) > maxPattern || h.MaxChars != 0 {
			return invalid("pattern", fmt.Sprintf("a regular expression of 1 to %d characters, without maxChars", maxPattern))
		}
		if _, err := regexp.Compile(h.Pattern); err != nil {
			return invalid("pattern", "a regular expression (RE2)")
		}
	case ActionCap:
		if h.MaxChars < minCap || h.MaxChars > maxCap || h.Pattern != "" {
			return invalid("maxChars", fmt.Sprintf("between %d and %d, without pattern", minCap, maxCap))
		}
	default:
		return invalid("action", "allow, deny, confirm, trust, redact or cap")
	}
	return nil
}

func patterns(field string, list []string, maxLen int, ok func(string) bool) error {
	if len(list) > maxPatterns {
		return invalid(field, fmt.Sprintf("at most %d", maxPatterns))
	}
	for _, p := range list {
		if p == "" || utf8.RuneCountInString(p) > maxLen || !ok(p) {
			return invalid(field, fmt.Sprintf("names of 1 to %d characters, a trailing * for a prefix", maxLen))
		}
	}
	return nil
}

// matches reports whether value is one of the patterns; empty patterns
// match every value.
func matches(patterns []string, value string) bool {
	if len(patterns) == 0 {
		return true
	}
	return slices.ContainsFunc(patterns, func(p string) bool { return matchOne(p, value) })
}

// applies reports whether h is about the call c: its tool, and any of
// its targets, so a rule on a thread's first message covers reading the
// thread through a reply.
func (h Hook) applies(c runs.HookCall) bool {
	if !matches(h.Tools, c.Tool) {
		return false
	}
	if len(c.Targets) == 0 {
		return matches(h.Targets, "")
	}
	return slices.ContainsFunc(c.Targets, func(t string) bool { return matches(h.Targets, t) })
}

// matchOne reports whether value matches the pattern p: a destination
// pattern by its kind (destinationMatches), any other exactly or, ending
// in *, by the rest as a prefix.
func matchOne(p, value string) bool {
	if ok, isDestination := destinationMatches(p, value); isDestination {
		return ok
	}
	if prefix, ok := strings.CutSuffix(p, "*"); ok {
		return strings.HasPrefix(value, prefix)
	}
	return p == value
}
