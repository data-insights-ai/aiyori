// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// A yes counts until its member's erasure marks it.
func TestAConsentMarkedErasedIsNoYes(t *testing.T) {
	yes := invocations.Consent{SaidAt: time.Now()}
	if !yes.Counts() {
		t.Error("a yes does not count")
	}
	yes.ErasedAt = time.Now()
	if yes.Counts() {
		t.Error("an erased yes counts")
	}
}

// The sweep goes on past one batch until nothing is left to forget.
func TestTheSweepForgetsEveryBatch(t *testing.T) {
	store := invocationstest.NewStore()
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	const many = 2500
	for range many {
		err := store.OpenInvocation(t.Context(), invocations.Invocation{
			ID: uuid.NewV7(), AgentID: uuid.NewV7(), AskerID: uuid.NewV7(), ChannelID: uuid.NewV7(),
			Trigger: invocations.TriggerMention, Grant: invocations.Grant{Reach: invocations.ReachMessage},
			Runtime: invocations.RuntimeHosted, CreatedAt: old,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	s := invocations.NewService(invocations.Ports{Store: store, Holds: (&invocationstest.Holds{}).Held})
	n, err := s.ForgetAskersBefore(t.Context(), old.Add(time.Hour))
	if err != nil || n != many {
		t.Errorf("forgot %d, %v", n, err)
	}
}
