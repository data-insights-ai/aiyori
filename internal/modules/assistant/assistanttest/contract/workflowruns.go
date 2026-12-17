// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// workflowRuns: a workflow's assistant step is stored with its workflow
// run, the channel that pays it and no message, for the workflow's owner.
// It shares the paying channel's hour with that channel's event rules,
// either way round, wherever it answers: the channel it answers in counts
// it not. It counts in the owner's hour, and with PersonPerHour the
// owner's hour holds it too.
func workflowRuns(t *testing.T, s Stores) {
	ctx, ada, bot, channel, place := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	flow := func(minute int, billed uuid.UUID) runs.Run {
		r := run(ada, bot, runs.TriggerWorkflow, minute)
		r.ChannelID, r.BilledChannelID, r.MessageID, r.WorkflowRunID = place, billed, uuid.UUID{}, uuid.NewV7()
		return r
	}
	rule := func(minute int, in uuid.UUID) runs.Run {
		r := run(bot, bot, runs.TriggerEventRule, minute)
		r.ChannelID, r.EventRuleID = in, uuid.NewV7()
		return r
	}
	first := start(t, s, flow(1, channel))
	got := must(s.Runs.Run(ctx, first.ID))(t)
	if got.Trigger != runs.TriggerWorkflow || got.WorkflowRunID != first.WorkflowRunID || got.BilledChannelID != channel ||
		got.ChannelID != place || got.RequestedBy != ada || got.MessageID != (uuid.UUID{}) {
		t.Errorf("stored %+v", got)
	}
	start(t, s, rule(2, channel))
	if started := must(s.Runs.StartRun(ctx, flow(3, channel), 2))(t); started {
		t.Error("a step past the paying channel's hour, which an event rule shares")
	}
	if started := must(s.Runs.StartRun(ctx, rule(3, channel), 2))(t); started {
		t.Error("a rule past the channel's hour, which a step it pays shares")
	}
	if started := must(s.Runs.StartRun(ctx, rule(3, place), 1))(t); !started {
		t.Error("a step counts in the hour of the channel it answers in")
	}
	if started := must(s.Runs.StartRun(ctx, flow(3, uuid.NewV7()), 2))(t); !started {
		t.Error("another channel's step counts this channel's runs")
	}
	if started := must(s.Runs.StartRun(ctx, run(ada, bot, runs.TriggerMention, 3), 2))(t); started {
		t.Error("the steps for the owner count not in the owner's hour")
	}
	owned := flow(4, uuid.NewV7())
	owned.PersonPerHour = 2
	if started := must(s.Runs.StartRun(ctx, owned, 10))(t); started {
		t.Error("a step past its owner's own hour")
	}
	owned.PersonPerHour = 3
	if started := must(s.Runs.StartRun(ctx, owned, 10))(t); !started {
		t.Error("a step within its owner's own hour")
	}
}

// workflowRunCosts: what a workflow run's assistant steps cost is summed
// by the workflow run, each attempt's usage added; a run without steps
// that cost is left out.
func workflowRunCosts(t *testing.T, s Stores) {
	ctx, ada, bot, workflowRun := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	step := func(minute int, cost float64) {
		r := run(ada, bot, runs.TriggerWorkflow, minute)
		r.MessageID, r.WorkflowRunID, r.BilledChannelID = uuid.UUID{}, workflowRun, r.ChannelID
		start(t, s, r)
		r.State, r.Usage = chat.AnswerDone, runs.Usage{CostUSD: cost}
		if err := s.Runs.FinishRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	step(1, 0.5)
	step(2, 0.25)
	got := must(s.Runs.WorkflowRunCosts(ctx, []uuid.UUID{workflowRun, uuid.NewV7()}))(t)
	if len(got) != 1 || got[workflowRun] != 0.75 {
		t.Errorf("costs %v", got)
	}
}
