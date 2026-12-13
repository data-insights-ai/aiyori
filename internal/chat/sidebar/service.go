// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package sidebar is how a person arranges their conversations: the
// sections of their sidebar, built in and their own, each sorted its way.
// It builds on chat's kernel (chat.Kernel).
package sidebar

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what the sidebar keeps in chat's database: chat's store with
// the sidebars; chat's postgres store implements it.
type Store interface {
	chat.Store
	// Sidebar is the person's stored sidebar, ErrNotFound before the first
	// change.
	Sidebar(ctx context.Context, userID uuid.UUID) (Sidebar, error)
	// SetSidebar stores the sidebar in place of the one stored at was, or
	// as the first with was nil; false when the stored one is another.
	SetSidebar(ctx context.Context, sb Sidebar, was *time.Time) (bool, error)
	// MemberChannelsAmong lists the channels of ids the person is in.
	MemberChannelsAmong(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Service is the sidebars.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds the sidebars on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}
