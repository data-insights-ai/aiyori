// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/rules"
)

// A yes a hold keeps after its member's erasure counts no more.
func TestAnErasedYesIsNoYes(t *testing.T) {
	yes := rules.Consent{ChannelID: uuid.NewV7(), AgentID: uuid.NewV7(), MemberID: uuid.NewV7()}
	if !yes.Counts() {
		t.Error("a yes does not count")
	}
	yes.ErasedAt = yes.SaidAt.AddDate(0, 0, 1)
	if yes.Counts() {
		t.Error("an erased yes counts")
	}
}
