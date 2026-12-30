// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// The API shows a message's cards and command, and none of a deleted one, should a
// store still hand them over.
func TestTheAPIShowsCardsAndACommandButNoneOfADeletedMessage(t *testing.T) {
	m := chat.MessageView{Cards: []rich.Card{{Title: "Build 42"}}, Command: &chat.Command{UserID: uuid.NewV7(), Text: "/build 42"}}
	if got := chathttp.ToMessage(t.Context(), m); got.Cards == nil || len(*got.Cards) != 1 || got.Command == nil || got.Command.Text != "/build 42" {
		t.Errorf("cards %v, command %v", got.Cards, got.Command)
	}
	m.DeletedAt = new(time.Now())
	if got := chathttp.ToMessage(t.Context(), m); got.Cards != nil || got.Command != nil {
		t.Errorf("a deleted message's cards %v, command %v", got.Cards, got.Command)
	}
}
