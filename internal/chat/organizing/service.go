// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package organizing is how messages are marked to be found again: a
// channel's pins, which its members share, and a person's saved
// messages. It builds on chat's kernel (chat.Kernel).
package organizing

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what pins and saves keep in chat's database: chat's store,
// with the pins and saves; chat's postgres store implements it.
type Store interface {
	chat.Store
	// InsertPin pins a message to its channel; false when it was pinned.
	InsertPin(ctx context.Context, p Pin) (bool, error)
	CountPins(ctx context.Context, channelID uuid.UUID) (int, error)
	// Pins lists a channel's pins of messages that are not deleted, last
	// pinned first, up to limit.
	Pins(ctx context.Context, channelID uuid.UUID, limit int) ([]Pin, error)
	// InsertSaved saves a message for a person; false when it was saved.
	InsertSaved(ctx context.Context, s Saved) (bool, error)
	// DeleteSaved forgets a save; false when there was none.
	DeleteSaved(ctx context.Context, userID, messageID uuid.UUID) (bool, error)
	// SavedOf lists a person's saves of messages that are not deleted,
	// older than the cursor id, newest first.
	SavedOf(ctx context.Context, userID, before uuid.UUID, limit int) ([]Saved, error)
}

// Service is the pins and saves.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds pins and saves on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}
