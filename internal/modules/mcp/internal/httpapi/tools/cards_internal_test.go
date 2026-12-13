// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// An agent reads a message's cards, and none of a deleted one, whatever
// the API answered.
func TestAnAgentReadsCardsButNoneOfADeletedMessage(t *testing.T) {
	l := &lookup{people: map[string]string{}}
	cards := &[]api.MessageCard{{Title: new("Build 42")}}
	if got := l.compact(api.Message{Cards: cards}); len(got.Cards) != 1 {
		t.Errorf("cards %+v", got.Cards)
	}
	if got := l.compact(api.Message{Cards: cards, Deleted: true}); got.Cards != nil {
		t.Errorf("a deleted message's cards %+v", got.Cards)
	}
}
