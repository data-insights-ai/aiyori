// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// The decisions a hook's entry in the audit log names.
const (
	decisionDenied    = "denied"
	decisionConfirm   = "confirm"
	decisionConfirmed = "confirmed"
	decisionRedacted  = "redacted"
	decisionCapped    = "capped"
	// decisionTrusted: a trust rule let a call that would ask run, with
	// its level after the colon.
	decisionTrusted = "trusted:"
	// decisionWouldDeny and the like: an audit-mode hook that would have
	// acted.
	decisionAudit = "audit:"
)

// redacted is what a redact hook puts in place of a match.
const redacted = "[redacted]"

// Chain is the hooks of one run in their order: by scope, the
// organization's first, then by priority (lower first) and name, as
// SEP-2624 orders mutators. It implements assistant.Chain.
type Chain struct {
	hooks    []Hook
	patterns map[uuid.UUID]*regexp.Regexp
	// policy caps the people's trust rules; now is when the run
	// decides, against which rules end.
	policy Policy
	now    time.Time
	// reread is c under the policy as stored now (Current); nil for a
	// chain no store made, which keeps its own.
	reread func(ctx context.Context, c *Chain) (*Chain, error)
}

// Current implements assistant.Chain: c under the organization's policy as
// stored now, at this time, or c itself when no store made it.
func (c *Chain) Current(ctx context.Context) (runs.Chain, error) {
	if c.reread == nil {
		return c, nil
	}
	return c.reread(ctx, c)
}

// NewChain orders hooks into a chain under the default policy, at the time
// it is made; Under sets another.
func NewChain(hooks []Hook) *Chain {
	c := &Chain{hooks: slices.Clone(hooks), patterns: map[uuid.UUID]*regexp.Regexp{}, policy: DefaultPolicy(), now: time.Now()}
	slices.SortFunc(c.hooks, func(a, b Hook) int {
		return cmp.Or(cmp.Compare(rank[a.Scope], rank[b.Scope]), cmp.Compare(a.Priority, b.Priority),
			strings.Compare(a.Name, b.Name), a.ID.Compare(b.ID))
	})
	for _, h := range c.hooks {
		if h.Action == ActionRedact {
			// Checked when it was stored; one that no longer compiles
			// redacts everything rather than nothing.
			re, err := regexp.Compile(h.Pattern)
			if err != nil {
				re = regexp.MustCompile(`(?s).+`)
			}
			c.patterns[h.ID] = re
		}
	}
	return c
}

// Offers implements assistant.Chain: an active deny for the tool on every
// target, or an active allow on every target that leaves it out, hides it.
func (c *Chain) Offers(tool string) bool {
	for _, h := range c.hooks {
		if h.Mode != ModeActive || len(h.Targets) > 0 {
			continue
		}
		switch {
		case h.Action == ActionDeny && matches(h.Tools, tool),
			h.Action == ActionAllow && !matches(h.Tools, tool):
			return false
		}
	}
	return true
}

// Request implements assistant.Chain. The request phase has no mutators
// (rule hooks redact and cap results); its validators all run, as
// SEP-2624's run in parallel: a failed one denies, whatever the others
// say, so no trust rule and no other scope lifts a denial; a confirm asks
// the person unless they confirmed. Past them, a guarded action asks
// unless an organization rule names it, and a call that asks by default
// or sends out after a tool result asks unless a trust rule holds for it
// (docs/explanation/trust-rules.md); the caller applies the trusted rule's countermeasures.
func (c *Chain) Request(call runs.HookCall) runs.Verdict {
	v := c.validated(call)
	if v.Outcome != runs.OutcomePass || call.Confirmed {
		return v
	}
	if call.Confirm {
		return c.ask(v, runs.Ask{Reason: runs.AskAlways})
	}
	if guards := c.unlifted(call); len(guards) > 0 {
		return c.ask(v, runs.Ask{Reason: runs.AskGuard, Guard: guards[0]})
	}
	if !call.Asks && (!call.Outbound || !call.Tainted) {
		v.Cleared = true
		return v
	}
	if t := c.trusted(call); t != nil {
		v.Trust, v.Cleared = t, true
		v.Applied = append(v.Applied, runs.Applied{HookID: t.Hook, Decision: decisionTrusted + string(t.Level)})
		return v
	}
	reason := runs.AskDefault
	if !call.Asks {
		reason = runs.AskAfterResult
	}
	return c.ask(v, runs.Ask{Reason: reason, Levels: c.Levels(call)})
}

// validated is what the validators decide on call: a denial wins over a
// confirm rule.
func (c *Chain) validated(call runs.HookCall) runs.Verdict {
	v := runs.Verdict{Outcome: runs.OutcomePass}
	for _, h := range c.hooks {
		decision := h.validate(call)
		if decision == "" {
			continue
		}
		if h.Mode == ModeAudit {
			v.Applied = append(v.Applied, runs.Applied{HookID: h.ID, Decision: decisionAudit + decision})
			continue
		}
		v.Applied = append(v.Applied, runs.Applied{HookID: h.ID, Decision: decision})
		switch {
		case decision == decisionDenied && v.Outcome != runs.OutcomeDeny:
			v.Outcome, v.Hook = runs.OutcomeDeny, h.ID
		case decision == decisionConfirm && v.Outcome == runs.OutcomePass:
			v.Outcome, v.Hook, v.Ask = runs.OutcomeConfirm, h.ID, runs.Ask{Reason: runs.AskRule}
		}
	}
	return v
}

// ask makes v ask the person for why, as no hook of its own does.
func (c *Chain) ask(v runs.Verdict, why runs.Ask) runs.Verdict {
	v.Outcome, v.Ask = runs.OutcomeConfirm, why
	v.Applied = append(v.Applied, runs.Applied{HookID: uuid.Nil(), Decision: decisionConfirm})
	return v
}

// validate is what a validator decides on call: denied, confirm,
// confirmed, or empty when it passes without a word.
func (h Hook) validate(call runs.HookCall) string {
	switch h.Action {
	case ActionAllow:
		if !h.applies(call) {
			return decisionDenied
		}
	case ActionDeny:
		if h.applies(call) {
			return decisionDenied
		}
	case ActionConfirm:
		switch {
		case !h.applies(call):
		case call.Confirmed:
			return decisionConfirmed
		default:
			return decisionConfirm
		}
	case ActionTrust, ActionRedact, ActionCap:
	}
	return ""
}

// Response implements assistant.Chain. The response phase has no
// validators; its mutators run one after the other in the chain's order,
// each on what the one before returned. They act on the result's message
// texts before the result is encoded, so a pattern matches the text as
// written (across its lines too), and a cut counts the texts' characters
// in all.
func (c *Chain) Response(call runs.HookCall, texts []string) ([]string, []runs.Applied) {
	var applied []runs.Applied
	for _, h := range c.hooks {
		if h.Type() != "mutation" || !h.applies(call) {
			continue
		}
		changed, decision := c.mutate(h, texts)
		if slices.Equal(changed, texts) {
			continue
		}
		if h.Mode == ModeAudit {
			applied = append(applied, runs.Applied{HookID: h.ID, Decision: decisionAudit + decision})
			continue
		}
		applied = append(applied, runs.Applied{HookID: h.ID, Decision: decision})
		texts = changed
	}
	return texts, applied
}

func (c *Chain) mutate(h Hook, texts []string) ([]string, string) {
	out := slices.Clone(texts)
	if h.Action == ActionRedact {
		for i, t := range out {
			out[i] = c.patterns[h.ID].ReplaceAllLiteralString(t, redacted)
		}
		return out, decisionRedacted
	}
	left := h.MaxChars
	for i, t := range out {
		runes := []rune(t)
		switch {
		case left <= 0:
			out[i] = ""
		case len(runes) > left:
			out[i] = string(runes[:left]) + " [cut]"
		}
		left -= len(runes)
	}
	return out, decisionCapped
}

var _ runs.Chain = (*Chain)(nil)

// Gate implements assistant.Chain: the active allow, deny and confirm
// hooks, in the chain's order, as data.
func (c *Chain) Gate(tool string) runs.Gate {
	var g runs.Gate
	for _, h := range c.hooks {
		if h.Mode != ModeActive || (h.Action != ActionAllow && h.Action != ActionDeny && h.Action != ActionConfirm) {
			continue
		}
		g.Rules = append(g.Rules, runs.GateRule{Action: string(h.Action), Tool: matches(h.Tools, tool), Targets: slices.Clone(h.Targets)})
	}
	return g
}

// Under sets the policy the chain caps trust rules by and the time it
// decides at.
func (c *Chain) Under(p Policy, now time.Time) *Chain {
	c.policy, c.now = p, now
	return c
}
