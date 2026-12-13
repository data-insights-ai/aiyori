// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package records is what chat keeps of a person and for how long:
// retention's expiry of old threads, a person's data export (their
// messages, reactions and personal data), the erasure of a member's
// account and of a demo visitor. It acts for compliance, which checks the
// caller (docs/adr/0016-retention-and-personal-data.md), and builds on
// chat's kernel (chat.Kernel).
package records

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what records needs of chat's database: chat's store, with
// retention's and the visitor erasure's queries; chat's postgres store
// implements it.
type Store interface {
	chat.Store
	RetentionStore
	VisitorStore
	HoldStore
}

// Bodies reads messages' text through the core's BodyReader port
// (docs/adr/0006-end-to-end-encryption.md); chat's core implements it.
type Bodies interface {
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
}

// Service is chat's records.
type Service struct {
	k      chat.Kernel
	store  Store
	bodies Bodies
}

// New builds records on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store, bodies: core}
}
