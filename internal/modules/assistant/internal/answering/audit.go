// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package answering is the assistant's answer loop: it answers mentions and
// observes channels in rounds of model calls. The commands build on its
// rounds, so a slash command runs under the same rules as an answer
// (../../README.md, "Follow a tool call").
//
// answering.go is an answer's job from start to close on the Answerer's
// ports (TurnPorts, ToolPorts, SpendPorts, WaitPorts); prompt.go builds
// its call from what it read (package reading); toolset.go and
// progress.go build the run's tools (report_progress, ask_person);
// streaming.go runs the rounds and makes an answer wait; rounds.go is
// Rounds, a run's configuration, and RunState, how far it got, with a
// round and one tool call; ondemand.go runs call_tool as the tool it
// names and tracks what was loaded; request.go is a call's request phase,
// with the countermeasures of package trust; resuming.go and waiting.go
// resume a decided confirmation once and close what waits too long or
// was stopped; held.go keeps the text of an answer held for its person
// (package review); observe.go is the observer's decision; sources.go
// names what the modules' tools read; outcome.go and audit.go are how a
// run ended and what the audit log records of it.
package answering

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/trust"
)

// answeredEntry records an answer by its identifiers and how it ended,
// never its text, with the tokens it used, cache reads and writes apart,
// and whether writing the summary failed:
// the assistant acted, for the person who mentioned it, or on the event
// rule it names.
func answeredEntry(r runs.Run) audit.Entry {
	outcome := audit.OutcomeSuccess
	if r.State != chat.AnswerDone {
		outcome = audit.OutcomeFailure
	}
	return audit.Entry{
		Action: audit.AssistantAnswered, Target: "messages/" + r.ID.String(), Actor: r.AssistantID, Outcome: outcome,
		Details: map[string]string{
			"requestedBy": r.RequestedBy.String(), audit.Run: r.ID.String(), "trigger": string(r.Trigger), "payer": string(r.Payer),
			"channel": r.ChannelID.String(), "message": r.MessageID.String(), "state": string(r.State), "problem": string(r.Problem),
			"key": keyOf(r), "keyScope": string(r.KeyScope), "provider": r.Provider, "model": r.Usage.Model,
			"inputTokens": strconv.Itoa(r.Usage.InputTokens), "outputTokens": strconv.Itoa(r.Usage.OutputTokens),
			"cacheReadTokens": strconv.Itoa(r.Usage.CacheReadTokens), "cacheWriteTokens": strconv.Itoa(r.Usage.CacheWriteTokens),
			"compactionFailed": strconv.FormatBool(r.CompactionFailed), "eventRule": ruleOf(r),
		},
	}
}

// ruleOf names the event rule that started a run; empty for any other.
func ruleOf(r runs.Run) string {
	if r.EventRuleID == (uuid.UUID{}) {
		return ""
	}
	return r.EventRuleID.String()
}

// keyOf names the key that paid a run: its id, "configured" for the
// fallback key of the configuration, empty when none paid.
func keyOf(r runs.Run) string {
	switch {
	case r.KeyID != uuid.Nil():
		return r.KeyID.String()
	case r.KeyScope != "":
		return "configured"
	default:
		return ""
	}
}

// audit records a tool call and the hooks that applied to it, by
// identifiers and names, never its input or result (docs/explanation/agent-tools.md).
func (r *looping) audit(ctx context.Context, c runs.HookCall, how string, applied []runs.Applied) {
	r.trace(ctx, c, how, applied, trust.Trace{})
}

// trace records a tool call, the hooks that applied to it and how it was
// decided (docs/explanation/trust-rules.md), by identifiers and names, never its input or
// result (docs/explanation/agent-tools.md): a destination only as known or new.
func (r *looping) trace(ctx context.Context, c runs.HookCall, how string, applied []runs.Applied, tr trust.Trace) {
	hooks := make([]string, len(applied))
	for i, h := range applied {
		hooks[i] = h.HookID.String() + ":" + h.Decision
	}
	outcome := audit.OutcomeSuccess
	if how != "called" {
		outcome = audit.OutcomeFailure
	}
	var targets []string
	for _, t := range c.Targets {
		if !slices.ContainsFunc(c.Destinations, func(d runs.Destination) bool { return d.Target() == t }) {
			targets = append(targets, runs.AuditTarget(t))
		}
	}
	r.Log.Record(ctx, audit.Entry{
		Action: audit.AssistantToolCalled, Target: r.Target, Actor: r.Run.AssistantID, Outcome: outcome,
		Details: map[string]string{
			"requestedBy": r.Run.RequestedBy.String(), audit.Run: r.Run.ID.String(), "trigger": string(r.Run.Trigger), "payer": string(r.Run.Payer),
			"channel": r.Run.ChannelID.String(), "tool": c.Tool, "toolTarget": strings.Join(targets, ","), "outcome": how,
			"hooks": strings.Join(hooks, ","), "decidedBy": tr.DecidedBy, "tainted": strconv.FormatBool(c.Tainted),
			"taintedBy": strings.Join(tr.TaintedBy, ","), "destinations": trust.Seen(c.Destinations),
			"judge": tr.Judge, "rate": tr.Rate,
		},
	})
}
