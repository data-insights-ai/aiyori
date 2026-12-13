// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"slices"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// toSystem is a system message's record as the API shows it; nil for any
// other message. A change of a text carries both texts, empty ones too.
func toSystem(s *chat.System) *api.SystemEvent {
	if s == nil {
		return nil
	}
	out := &api.SystemEvent{Kind: api.SystemEventKind(s.Shown())}
	if s.UserID != (uuid.UUID{}) {
		out.UserId = new(types.UUID(s.UserID))
	}
	if slices.Contains([]chat.SystemKind{chat.SystemRenamed, chat.SystemTopic, chat.SystemDescription}, s.Kind) {
		out.From, out.To = new(s.From), new(s.To)
	}
	return out
}
