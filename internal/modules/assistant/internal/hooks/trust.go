// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Policy is the organization's caps on its people's trust rules (docs/explanation/trust-rules.md): the highest level per tool group (a group it does not name:
// LevelAll), whether a rule may cover every outbound tool, mail only to
// its own domains, how long a personal rule holds, the default rate caps
// and whether a rule holds in runs nobody waits on. The judge has no
// switch. An organization's own trust rules are not capped.
type Policy struct {
	MaxLevels        map[string]runs.Level
	Blanket          bool
	InternalMailOnly bool
	InternalDomains  []string
	// RuleDays is how many days a personal rule holds; 0 for no end.
	RuleDays        int
	CallsPerHour    int
	ExternalPerHour int
	Unattended      bool
	UpdatedBy       uuid.UUID
	UpdatedAt       time.Time
}

// Groups are every tool group the caps name.
var Groups = []string{
	module.ToolGroupCalendar, module.ToolGroupDrive, module.ToolGroupDocuments, module.ToolGroupMail,
	runs.GroupWeb, runs.GroupBrowser, runs.GroupSandbox, runs.GroupConnectors, runs.GroupSkills,
}

// The bounds of the policy and of a rule's own caps.
const (
	// BlanketDays is how long a person's rule for every outbound tool
	// holds before the card offers it again.
	BlanketDays     = 30
	maxRuleDays     = 3650
	maxPerHour      = 1000
	maxDomains      = 50
	defaultCalls    = 30
	defaultExternal = 20
)

// DefaultPolicy is the policy of an organization that set none: every
// level, defaults for the rate caps, nothing unattended.
func DefaultPolicy() Policy {
	return Policy{Blanket: true, CallsPerHour: defaultCalls, ExternalPerHour: defaultExternal}
}

// Cap is the highest level a person may choose for a tool of group. A
// tool without a group gets the lowest cap the organization set, so no
// tool escapes its caps for lack of one.
func (p Policy) Cap(group string) runs.Level {
	if l, ok := p.MaxLevels[group]; ok {
		return l
	}
	lowest := runs.LevelAll
	if group == "" {
		for _, l := range p.MaxLevels {
			if l.Rank() < lowest.Rank() {
				lowest = l
			}
		}
	}
	return lowest
}

// Internal says domain is one of the organization's own.
func (p Policy) Internal(domain string) bool {
	return slices.ContainsFunc(p.InternalDomains, func(d string) bool { return strings.EqualFold(d, domain) })
}

// Check validates p.
func (p *Policy) Check() error {
	for g, l := range p.MaxLevels {
		if !slices.Contains(Groups, g) {
			return invalid("maxLevels", "keyed by the tool groups "+strings.Join(Groups, ", "))
		}
		if l != runs.LevelAsk && !slices.Contains(runs.Levels, l) {
			return invalid("maxLevels", "ask, conversation, target, tool or all")
		}
	}
	if len(p.InternalDomains) > maxDomains || slices.ContainsFunc(p.InternalDomains, func(d string) bool { return !validHost(d) }) {
		return invalid("internalDomains", fmt.Sprintf("at most %d domain names", maxDomains))
	}
	if p.InternalMailOnly && len(p.InternalDomains) == 0 {
		return invalid("internalDomains", "at least one with internalMailOnly")
	}
	if p.RuleDays < 0 || p.RuleDays > maxRuleDays {
		return invalid("ruleDays", fmt.Sprintf("between 0 and %d", maxRuleDays))
	}
	if p.CallsPerHour < 1 || p.CallsPerHour > maxPerHour || p.ExternalPerHour < 1 || p.ExternalPerHour > maxPerHour {
		return invalid("callsPerHour and externalPerHour", fmt.Sprintf("between 1 and %d", maxPerHour))
	}
	return nil
}

// checkTrust validates a trust rule's level and what it covers, and keeps
// every other rule's Trust empty. A person's and the organization's
// rules alone trust; only the organization's lift a guarded action.
func (h *Hook) checkTrust() error {
	if h.Action != ActionTrust {
		if !reflect.ValueOf(h.Trust).IsZero() {
			return invalid("level, channelId, unattended, guards and rate caps", "only for trust")
		}
		return nil
	}
	t := h.Trust
	if h.Scope != ScopeOrganization && h.Scope != ScopePerson {
		return invalid("scope", "organization or person for trust")
	}
	if t.CallsPerHour < 0 || t.CallsPerHour > maxPerHour || t.ExternalPerHour < 0 || t.ExternalPerHour > maxPerHour {
		return invalid("callsPerHour and externalPerHour", fmt.Sprintf("between 0 and %d", maxPerHour))
	}
	if err := checkGuards(h.Scope, t.Guards, h.Tools); err != nil {
		return err
	}
	if t.Unattended && t.Level != runs.LevelTarget {
		return invalid("unattended", "only for a rule of level target")
	}
	if (t.ChannelID != uuid.UUID{}) != (t.Level == runs.LevelConversation) {
		return invalid("channelId", "the conversation of a rule of level conversation, and only there")
	}
	return h.checkLevel()
}

// checkLevel validates what a trust rule covers at its level: named
// tools, destinations, or everything.
func (h *Hook) checkLevel() error {
	named := len(h.Tools) > 0 && !slices.Contains(h.Tools, "*")
	switch t := h.Trust; t.Level {
	case runs.LevelConversation, runs.LevelTool:
		if !named || len(h.Targets) > 0 {
			return invalid("tools", "named for level "+string(t.Level)+", none only *, without targets")
		}
	case runs.LevelTarget:
		if len(h.Targets) == 0 || slices.ContainsFunc(h.Targets, func(p string) bool { return !DestinationPattern(p) }) {
			return invalid("targets", "destinations for level target: "+
				"mail:<address>, mail:@<domain>, host:<name>, host:*.<domain>, host:**.<domain>, "+
				"folder:<id> or file:<id>")
		}
	case runs.LevelAll:
		if len(h.Tools) > 0 || len(h.Targets) > 0 {
			return invalid("tools and targets", "absent for level all")
		}
	default:
		return invalid("level", "conversation, target, tool or all")
	}
	return nil
}

// knownGuards are the guards a rule may name.
var knownGuards = []module.Guard{
	module.GuardCredentials, module.GuardPublicShare, module.GuardDelete, module.GuardPayment, module.GuardFormulas,
}

func checkGuards(scope Scope, guards, tools []string) error {
	if len(guards) == 0 {
		return nil
	}
	if scope != ScopeOrganization {
		return invalid("guards", "only for the organization")
	}
	if len(tools) == 0 || slices.Contains(tools, "*") {
		return invalid("tools", "named for guards, none only *")
	}
	for _, g := range guards {
		if !slices.Contains(knownGuards, module.Guard(g)) {
			return invalid("guards", "credentials, publicShare, permanentDelete, payment or fetchingFormulas")
		}
	}
	return nil
}

// specificity orders the levels by how narrowly they lift: target, then
// conversation, tool, all.
var specificity = map[runs.Level]int{runs.LevelTarget: 0, runs.LevelConversation: 1, runs.LevelTool: 2, runs.LevelAll: 3}

// trusted is the trust rule that lifts call's question, the most
// specific of those that hold; nil when none does.
func (c *Chain) trusted(call runs.HookCall) *runs.Trusted {
	var best *Hook
	for i, h := range c.hooks {
		if h.Action != ActionTrust || h.Mode != ModeActive || !c.holds(h, call) {
			continue
		}
		if best == nil || specificity[h.Trust.Level] < specificity[best.Trust.Level] {
			best = &c.hooks[i]
		}
	}
	if best == nil {
		return nil
	}
	return &runs.Trusted{
		Hook: best.ID, Level: best.Trust.Level, Personal: best.Scope == ScopePerson,
		CallsPerHour:    perHour(*best, best.Trust.CallsPerHour, c.policy.CallsPerHour),
		ExternalPerHour: perHour(*best, best.Trust.ExternalPerHour, c.policy.ExternalPerHour),
		External:        c.external(call),
		Judge:           judged(call, best.Trust.Level, c.anyNew(call)),
	}
}

// perHour is rule h's cap, own when set, else the organization's; a
// person's rule never goes above the organization's.
func perHour(h Hook, own, policy int) int {
	if own <= 0 || h.Scope == ScopePerson && own > policy {
		return policy
	}
	return own
}

// holds says trust rule h lifts call: not ended, within the
// organization's caps for a person's rule, held in a run nobody waits on
// only as a target rule marked so, and covering the call at its level.
func (c *Chain) holds(h Hook, call runs.HookCall) bool {
	if h.Scope != ScopeOrganization && h.Scope != ScopePerson || !c.alive(h) || !c.unattendedOK(h, call) {
		return false
	}
	if h.Scope == ScopePerson && !c.withinCaps(h, call) {
		return false
	}
	switch h.Trust.Level {
	case runs.LevelConversation:
		return h.Trust.ChannelID == call.ChannelID && matches(h.Tools, call.Tool)
	case runs.LevelTarget:
		return matches(h.Tools, call.Tool) && c.covered(call, h)
	case runs.LevelTool:
		return matches(h.Tools, call.Tool)
	case runs.LevelAll:
		return true
	}
	return false
}

// alive says h has not ended: its own end, and a person's by the
// organization's lifetime of personal rules.
func (c *Chain) alive(h Hook) bool {
	if h.Trust.ExpiresAt != nil && !c.now.Before(*h.Trust.ExpiresAt) {
		return false
	}
	return h.Scope != ScopePerson || c.policy.RuleDays == 0 || c.now.Before(h.CreatedAt.AddDate(0, 0, c.policy.RuleDays))
}

// withinCaps says a person's rule h may lift call under the policy.
func (c *Chain) withinCaps(h Hook, call runs.HookCall) bool {
	if h.Trust.Level.Rank() > c.policy.Cap(call.Group).Rank() || h.Trust.Level == runs.LevelAll && !c.policy.Blanket {
		return false
	}
	return !c.policy.InternalMailOnly || c.external(call) == 0
}

// covered says every destination of call matches the target rule h or
// another target rule that holds for the call, and h matches at least
// one: a mail to two people passes only when both are allowed. A query, a
// reply's thread or an event's attendees, which no rule names, or a call
// without a destination, is never covered.
func (c *Chain) covered(call runs.HookCall, h Hook) bool {
	own := false
	for _, d := range call.Destinations {
		if !d.Matchable() || !c.allowlisted(call, d) {
			return false
		}
		own = own || matches(h.Targets, d.Target())
	}
	return own
}

// allowlisted says an active, living target rule allows d for call's
// tool: the person's own within the caps, or the organization's, and in a
// run nobody waits on only one that holds there, so a rule that holds
// cannot carry one that does not to a second destination.
func (c *Chain) allowlisted(call runs.HookCall, d runs.Destination) bool {
	return slices.ContainsFunc(c.hooks, func(h Hook) bool {
		return h.Action == ActionTrust && h.Mode == ModeActive && h.Trust.Level == runs.LevelTarget && c.alive(h) &&
			c.unattendedOK(h, call) &&
			matches(h.Tools, call.Tool) && slices.ContainsFunc(h.Targets, func(p string) bool { return matchOne(p, d.Target()) }) &&
			(h.Scope != ScopePerson || c.withinCaps(h, call))
	})
}

// anyNew says call sends somewhere the destination check did not find
// and no target rule allows, or names no destination at all (a script, a
// connector's call), which the check cannot vouch for.
func (c *Chain) anyNew(call runs.HookCall) bool {
	if len(call.Destinations) == 0 {
		return true
	}
	return slices.ContainsFunc(call.Destinations, func(d runs.Destination) bool {
		return !d.Known && (!d.Matchable() || !c.allowlisted(call, d))
	})
}

// external counts call's mail recipients outside the organization's
// domains, and a reply's thread or an event's attendees as one each:
// their recipients are not resolved, so they count as outside.
func (c *Chain) external(call runs.HookCall) int {
	n := 0
	for _, d := range call.Destinations {
		if d.Implicit() || d.Kind == string(module.DestinationMail) && !c.policy.Internal(d.Domain()) {
			n++
		}
	}
	return n
}

// unlifted are the guarded actions of call that no active organization
// trust rule names for its tool.
func (c *Chain) unlifted(call runs.HookCall) []string {
	return slices.DeleteFunc(slices.Clone(call.Guards), func(g string) bool {
		return slices.ContainsFunc(c.hooks, func(h Hook) bool {
			return h.Action == ActionTrust && h.Mode == ModeActive && h.Scope == ScopeOrganization && c.alive(h) &&
				slices.Contains(h.Trust.Guards, g) && matches(h.Tools, call.Tool)
		})
	})
}

// Levels implements assistant.Chain: the levels the card offers the
// person for call within the organization's caps; a level target only
// for a call whose every destination a rule may name.
func (c *Chain) Levels(call runs.HookCall) []runs.Level {
	if c.policy.InternalMailOnly && c.external(call) > 0 {
		return nil
	}
	limit := c.policy.Cap(call.Group).Rank()
	var out []runs.Level
	for _, l := range runs.Levels {
		switch {
		case l.Rank() > limit,
			l == runs.LevelAll && !c.policy.Blanket,
			l == runs.LevelConversation && call.ChannelID == (uuid.UUID{}),
			l == runs.LevelTarget && !targetable(call),
			l != runs.LevelTarget && call.Unattended:
			continue
		}
		out = append(out, l)
	}
	return out
}

// targetable says a rule for a target can cover call: it names a
// destination, and each it names a rule may name.
func targetable(call runs.HookCall) bool {
	n := 0
	for _, d := range call.Destinations {
		switch {
		case !d.Matchable():
			return false
		default:
			n++
		}
	}
	return n > 0
}

// unattendedOK says h may lift call in a run nobody waits on: only a
// target rule marked so, and a person's only while the organization lets
// such rules hold there.
func (c *Chain) unattendedOK(h Hook, call runs.HookCall) bool {
	if !call.Unattended {
		return true
	}
	return h.Trust.Level == runs.LevelTarget && h.Trust.Unattended && (h.Scope != ScopePerson || c.policy.Unattended)
}

// judged says a call a rule of level lifts goes to the judge first: a
// broad rule's call after a tool result to a destination the check did
// not find, or one that sends out what no destination shows; a target
// rule's call after a tool result whose destination carries data of its
// own (docs/explanation/trust-rules.md).
func judged(call runs.HookCall, level runs.Level, anyNew bool) bool {
	if level == runs.LevelTarget {
		return call.Tainted && call.Payload
	}
	return level.Judged() && (call.Opaque || call.Tainted && call.Outbound && anyNew)
}

// Unattended implements assistant.Chain: a trust rule may let tool run
// in a run nobody waits on, as a workflow's assistant step is (docs/explanation/workflows.md,
// "Autonomy"): an organization's rule, or the asker's while the
// organization lets such rules hold, of level target and marked "also
// unattended". Whether it covers a call's destinations, and the caps,
// the request phase decides.
func (c *Chain) Unattended(tool string) bool {
	call := runs.HookCall{Tool: tool, Unattended: true}
	return slices.ContainsFunc(c.hooks, func(h Hook) bool {
		return h.Action == ActionTrust && h.Mode == ModeActive && (h.Scope == ScopeOrganization || h.Scope == ScopePerson) &&
			c.alive(h) && c.unattendedOK(h, call) && matches(h.Tools, tool)
	})
}
