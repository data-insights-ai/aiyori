// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// The API shows a message's cards, and none of a deleted one, should a
// store still hand them over.
func TestTheAPIShowsCardsButNoneOfADeletedMessage(t *testing.T) {
	m := chat.MessageView{Cards: []rich.Card{{Title: "Build 42"}}}
	if got := chathttp.ToMessage(t.Context(), m); got.Cards == nil || len(*got.Cards) != 1 {
		t.Errorf("cards %v", got.Cards)
	}
	m.DeletedAt = new(time.Now())
	if got := chathttp.ToMessage(t.Context(), m); got.Cards != nil {
		t.Errorf("a deleted message's cards %v", *got.Cards)
	}
}
