// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// An agent reads a message's cards and who typed its command, and none of a
// deleted one, whatever the API answered.
func TestAnAgentReadsCardsAndACommandButNoneOfADeletedMessage(t *testing.T) {
	ada := uuid.NewV7()
	l := &lookup{people: map[string]string{ada.String(): "Ada"}}
	typed := &api.MessageCommand{UserId: types.UUID(ada), Text: "/build 42", WorkflowName: "Build"}
	cards := &[]api.MessageCard{{Title: new("Build 42")}}
	if got := l.compact(api.Message{Cards: cards, Command: typed}); len(got.Cards) != 1 || got.Command != "/build 42, typed by Ada" {
		t.Errorf("cards %+v, command %q", got.Cards, got.Command)
	}
	if got := l.compact(api.Message{Cards: cards, Command: typed, Deleted: true}); got.Cards != nil || got.Command != "" {
		t.Errorf("a deleted message's cards %+v, command %q", got.Cards, got.Command)
	}
}
