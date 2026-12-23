// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"log/slog"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/trust"
)

// requestFor runs the request phase on p's call. It marks a script's read
// of the run's channel granted when the person confirmed the call and let
// it read, and a browser run confirmed when the person said yes to it.
// A call a trust rule lifts passes its countermeasures first (docs/explanation/trust-rules.md),
// each of which asks the person when it fails.
func (r *looping) requestFor(ctx context.Context, c *runs.ToolCall, hc runs.HookCall, t tools.Tool, p *tools.ToolArgs, tr *trust.Trace) runs.Verdict {
	if hc.Confirmed && p.AsksRead {
		p.ReadConfirmation = r.granted
	}
	p.Confirmed = hc.Confirmed
	if hc.Confirmed {
		p.Reply, p.Confirmation = r.reply, r.yes
	}
	chain := r.Chain
	if hc.Unattended && (hc.Writes || asksByDefault(hc)) {
		// The run's chain holds the policy of when it began; an admin who
		// since switched unattended rules off must stop this write.
		current, err := r.Chain.Current(ctx)
		if err != nil {
			assistant.LogOr(r.Logger).LogAttrs(ctx, slog.LevelError, "a run's trust policy", slog.String("run", r.Run.ID.String()), slog.Any("error", err))
			return r.asks(hc, runs.Verdict{}, runs.Ask{Reason: runs.AskDefault})
		}
		chain = current
	}
	v := r.request(chain, hc, t.Confirm || p.Confirm || p.AsksRead)
	if v.Trust != nil {
		v = r.countered(ctx, c, hc, v, t.CountedByAPI, tr)
	}
	if v.Outcome == runs.OutcomeConfirm {
		v.Ask.Group, v.Ask.Destinations = hc.Group, hc.Destinations
	}
	return v
}

// request runs the request phase on a call. A question, a script that
// asks to read the run's channel and setting a task ask the person
// (always) whatever the rules say; no rule lifts it. The loaders pass by
// the rules: they reach only what the chain offers, and the call of a
// tool they loaded passes its own.
func (r *looping) request(chain runs.Chain, hc runs.HookCall, always bool) runs.Verdict {
	if tools.Loads(hc.Tool) {
		return runs.Verdict{Outcome: runs.OutcomePass} // they reach only what the chain offers
	}
	verdict := chain.Request(hc)
	switch {
	case hc.Confirmed || verdict.Outcome != runs.OutcomePass:
	case always:
		return r.asks(hc, verdict, runs.Ask{Reason: runs.AskAlways})
	case asksByDefault(hc) && !verdict.Cleared:
		return r.asks(hc, verdict, runs.Ask{Reason: runs.AskDefault})
	}
	return verdict
}

// asksByDefault says hc asks the person unless a trust rule lifts it.
func asksByDefault(hc runs.HookCall) bool {
	return hc.Asks || hc.Outbound && hc.Tainted || len(hc.Guards) > 0
}

// described completes hc with what the prepared call p says: whether it
// asks by default, sends out, where it sends (checked against the
// person's words), which guarded actions it is, and what taints it
// (taint, also kept in tr). Each destination becomes a target too, so a
// deny rule that names one fails the call.
func (r *looping) described(hc runs.HookCall, c runs.ToolCall, t tools.Tool, p tools.ToolArgs, tr *trust.Trace) runs.HookCall {
	hc.Asks = hc.Asks || p.Asks
	hc.Outbound = t.ConfirmAfterResult || p.Outbound
	hc.Opaque, hc.Payload = p.Opaque, p.Payload
	hc.Destinations = trust.Known(p.Destinations, r.words())
	tr.TaintedBy = r.taint(c.Input, t.Spec.Schema, hc.Destinations)
	hc.Tainted = len(tr.TaintedBy) > 0
	hc.Guards = p.Guards
	hc.Targets = slices.Clone(p.Targets)
	for _, d := range hc.Destinations {
		hc.Targets = append(hc.Targets, d.Target())
	}
	return hc
}

// taint names what taints a call of input to ds (docs/explanation/trust-rules.md): the tools
// whose results the run read, and what of its context the person did not
// write (Foreign), unless the call sends only their own words
// (trust.Named).
func (r *looping) taint(input, schema map[string]any, ds []runs.Destination) []string {
	by := trust.Taint(r.Call.Turns)
	if len(r.Foreign) > 0 && !trust.Named(input, schema, ds, r.words()) {
		by = append(by, r.Foreign...)
	}
	return by
}

// countered applies a trust rule's countermeasures to a call it lifts
// (trust.Guard), each failure a question for the person; what the judge
// used is the run's.
func (r *looping) countered(ctx context.Context, c *runs.ToolCall, hc runs.HookCall, v runs.Verdict, counted bool, tr *trust.Trace) runs.Verdict {
	g := trust.Guard{Writer: r.Writer, Uses: r.Uses, Now: r.Now}
	why, asks, judged := g.Check(ctx, trust.Lifted{Call: *c, Rule: v.Trust, Words: r.words(), Run: r.Call, Counted: counted}, &r.streak, tr)
	if judged != nil {
		r.Usage = r.Usage.Plus(*judged)
	}
	if asks {
		return r.asks(hc, v, why)
	}
	return v
}

// asks turns v into a question for the person, with the levels they may
// choose; none for a call that always asks.
func (r *looping) asks(hc runs.HookCall, v runs.Verdict, why runs.Ask) runs.Verdict {
	if why.Reason != runs.AskAlways {
		why.Levels = r.Chain.Levels(hc)
	}
	v.Outcome, v.Trust, v.Ask = runs.OutcomeConfirm, nil, why
	v.Applied = append(v.Applied, runs.Applied{HookID: uuid.Nil(), Decision: "confirm"})
	return v
}

// decidedByPerson is the audit's name for the person's yes.
const decidedByPerson = "person"

// trusted marks a call that was decided before it waited as theirs who
// decided it.
func (r *looping) trusted(hc runs.HookCall, tr *trust.Trace) {
	if hc.Confirmed {
		tr.DecidedBy = r.decidedBy
	}
}

// words are the person's own words in this answer (trust.Words).
func (r *looping) words() []string { return trust.Words(r.Asking, r.reply, r.Call.Turns) }

// show shows a tool the run uses as a step on its answer, with the rule
// that let it run without asking (receipt); report_progress shows its own
// words instead.
func (r *looping) show(ctx context.Context, s chat.AnswerStep) {
	if r.step != nil && s.Tool != runs.ProgressTool {
		r.step(ctx, s)
	}
}
