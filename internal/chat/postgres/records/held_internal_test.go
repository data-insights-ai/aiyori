// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// The holds flatten to one row per channel and custodian, an open end
// standing for the earliest or latest time chat.held compares with.
func TestHoldsFlattenToOneRowPerChannelAndCustodian(t *testing.T) {
	channel, custodian := uuid.NewV7(), uuid.NewV7()
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a := heldArgs(chat.Held{{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{custodian}, From: from}})
	if len(a.kinds) != 2 || a.kinds[0] != "channel" || a.ids[0] != channel || a.kinds[1] != "custodian" || a.ids[1] != custodian {
		t.Fatalf("rows %+v", a)
	}
	if !a.froms[0].Equal(from) || !a.tos[0].Equal(openTo) {
		t.Errorf("bounds %v to %v", a.froms[0], a.tos[0])
	}
	if empty := heldArgs(nil); empty.kinds == nil || empty.ids == nil {
		t.Error("no hold is empty arrays, never NULL")
	}
}
