// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// HeldMessages is memory.Holds for a hold that covers messages alone, those
// the function returns: its custodian has nothing in the record.
type HeldMessages func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)

// HeldAmong implements memory.Holds.
func (h HeldMessages) HeldAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return h(ctx, ids)
}

// HeldScope implements memory.Holds.
func (HeldMessages) HeldScope(context.Context) (records.HeldScope, error) {
	return records.HeldScope{Custodians: []uuid.UUID{uuid.Max()}}, nil
}

var _ memory.Holds = HeldMessages(nil)
