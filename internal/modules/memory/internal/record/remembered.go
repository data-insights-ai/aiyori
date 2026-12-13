// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Remembered is what a channel keeps confirmed and open for a run that
// reads it: its decisions, open questions and open action items, newest
// first, at most MaxRemembered. It reads as the caller, the assistant or
// the person a command reads for; an end-to-end encrypted channel keeps
// none. A run sends them to the model as data, never as instructions.
func (s *Service) Remembered(ctx context.Context, channelID uuid.UUID) ([]memory.Entry, error) {
	if err := s.recordable(ctx, channelID); err != nil {
		return nil, err
	}
	return s.Store.Remembered(ctx, channelID, memory.MaxRemembered)
}
