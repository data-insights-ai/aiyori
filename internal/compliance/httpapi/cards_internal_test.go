// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// A person's export has the cards of their messages, and none of a
// deleted one.
func TestTheExportHasCardsButNoneOfADeletedMessage(t *testing.T) {
	m := records.AuthoredMessage{Cards: []rich.Card{{Title: "Build 42"}}}
	if got := message(m); got.Cards == nil || len(*got.Cards) != 1 {
		t.Errorf("cards %v", got.Cards)
	}
	m.DeletedAt = new(time.Now())
	if got := message(m); got.Cards != nil {
		t.Errorf("a deleted message's cards %v", *got.Cards)
	}
}
