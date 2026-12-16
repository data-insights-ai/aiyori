// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// workflowRuns: a workflow's assistant step is stored with its workflow
// run and no message, for the workflow's owner, and it shares the
// channel's hour with the event rules, either way round, and counts in
// the owner's hour (ADR 0037, "Billing"); another channel's count apart.
func workflowRuns(t *testing.T, s Stores) {
	ctx, ada, bot, channel := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	flow := func(minute int) runs.Run {
		r := run(ada, bot, runs.TriggerWorkflow, minute)
		r.ChannelID, r.MessageID, r.WorkflowRunID = channel, uuid.UUID{}, uuid.NewV7()
		return r
	}
	rule := func(minute int) runs.Run {
		r := run(bot, bot, runs.TriggerEventRule, minute)
		r.ChannelID, r.EventRuleID = channel, uuid.NewV7()
		return r
	}
	first := start(t, s, flow(1))
	got := must(s.Runs.Run(ctx, first.ID))(t)
	if got.Trigger != runs.TriggerWorkflow || got.WorkflowRunID != first.WorkflowRunID || got.RequestedBy != ada || got.MessageID != (uuid.UUID{}) {
		t.Errorf("stored %+v", got)
	}
	start(t, s, rule(2))
	if started := must(s.Runs.StartRun(ctx, flow(3), 2))(t); started {
		t.Error("a step past the channel's hour, which an event rule shares")
	}
	if started := must(s.Runs.StartRun(ctx, rule(3), 2))(t); started {
		t.Error("a rule past the channel's hour, which a step shares")
	}
	other := flow(3)
	other.ChannelID = uuid.NewV7()
	if started := must(s.Runs.StartRun(ctx, other, 2))(t); !started {
		t.Error("another channel's step counts this channel's runs")
	}
	if started := must(s.Runs.StartRun(ctx, run(ada, bot, runs.TriggerMention, 3), 2))(t); started {
		t.Error("the steps for the owner count not in the owner's hour")
	}
}
