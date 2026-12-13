// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// lifting is billing on the observed world's store that ends pauses for
// billing through chat, as internal/app wires it.
func (o *observed) lifting() *billing.Service {
	return billing.NewService(billing.Ports{
		Store: o.billStore, Spend: assistanttest.NewSpend(), Sealer: assistanttest.Sealer{}, Channels: o.harness,
		Pauses: o.chats, Models: assistanttest.TestModels, Fallback: assistanttest.Fallback,
		Now: func() time.Time { return o.now },
	})
}

func (o *observed) pause() chat.ObservePause {
	o.t.Helper()
	c, err := o.chats.Channel(o.ada, o.general)
	if err != nil {
		o.t.Fatal(err)
	}
	return c.ObservePause
}

// A change that could pay ends the pause at once, with channel.updated:
// removing the observer's limit ends a spending-limit pause, and a
// policy change one for no key; the next message is observed again.
func TestAChangeThatCouldPayEndsTheBillingPause(t *testing.T) {
	o := newObserved(t, `{"act":"none"}`)
	// Chat runs on the real clock; billing refuses a minute after the mode
	// was set, and after each lift.
	o.now = time.Now().Add(time.Minute)
	bills := o.lifting()
	if _, err := bills.SetPersonLimit(o.admin, o.helper.ID, 0); err != nil {
		t.Fatal(err)
	}
	o.observe(o.say("one"))
	if o.pause().Reason != chat.PauseSpendingLimit {
		t.Fatalf("pause %+v", o.pause())
	}
	o.chatStore.Events()
	if err := bills.DeletePersonLimit(o.admin, o.helper.ID); err != nil {
		t.Fatal(err)
	}
	if p := o.pause(); p.Paused(o.now) || countUpdated(o) != 1 {
		t.Errorf("pause %+v after the limit went", p)
	}
	if _, err := bills.SetPolicy(o.admin, billing.PolicyChannelAndUser); err != nil {
		t.Fatal(err)
	}
	o.observe(o.say("two"))
	if o.pause().Reason != chat.PauseBilling {
		t.Fatalf("pause %+v", o.pause())
	}
	if _, err := bills.SetPolicy(o.admin, billing.PolicyOrganization); err != nil {
		t.Fatal(err)
	}
	if p := o.pause(); p.Paused(o.now) {
		t.Errorf("pause %+v after the policy changed", p)
	}
	o.observe(o.say("three"))
	if len(o.decider.decided) != 1 {
		t.Errorf("%d decisions after the pauses ended", len(o.decider.decided))
	}
}

func countUpdated(o *observed) int {
	n := 0
	for _, e := range o.chatStore.Events() {
		if e.Type == chat.ChannelUpdated {
			n++
		}
	}
	return n
}

// A decision stopped at its time without a usage reported is recorded at
// the estimate, as a stopped answer is: a stopped call is never settled
// at nothing.
func TestAStoppedDecisionIsPaidAtTheEstimate(t *testing.T) {
	o := newObserved(t, `{"act":"none"}`)
	o.decider.stall = true
	o.limits.RunTimeout = time.Nanosecond // ends the call at once
	est := runs.Usage{Model: "claude-haiku-5", InputTokens: 90, CostUSD: 0.00003}
	o.writer.Estimated = est
	o.observe(o.say("one"))
	var got []runs.Run
	for _, r := range o.runs.All() {
		if r.Trigger == runs.TriggerObserve {
			got = append(got, r)
		}
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0].Usage, est) || got[0].State != chat.AnswerFailed {
		t.Errorf("runs %+v", got)
	}
}
