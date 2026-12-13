// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package observing is the life of a channel's observer beyond opening
// its answers: its pauses (a cap reached, billing refusing it) and their
// lift, and its end once its account is disabled. Observing a message
// stays in the root, where a post enqueues it in its transaction. It
// builds on chat's kernel (chat.Kernel).
package observing

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what the observers' pauses keep in chat's database: chat's
// store with the pauses; chat's postgres store implements it.
type Store interface {
	chat.Store
	// ChannelsObservedBy lists the channels whose observer is userID.
	ChannelsObservedBy(ctx context.Context, userID uuid.UUID) ([]chat.Channel, error)
	// SetObservePause stores only the pause of the channel's observer, so
	// the work role, which pauses it, updates no other column.
	SetObservePause(ctx context.Context, channelID uuid.UUID, p chat.ObservePause) error
	// LiftObservePause ends the pause of the channel's observer and records
	// at as when it was lifted.
	LiftObservePause(ctx context.Context, channelID uuid.UUID, at time.Time) error
	// ChannelsPausedForBilling lists the channels whose observer billing
	// paused until after now.
	ChannelsPausedForBilling(ctx context.Context, now time.Time) ([]chat.Channel, error)
}

// Service is the observers' pauses and end.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds the observers' pauses and end on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}
