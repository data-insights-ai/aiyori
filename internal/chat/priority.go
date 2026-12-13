// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"fmt"
	"time"
	"uuid"
)

// PriorityLevel is how pressing a thread's first message is, as in
// Mattermost; the empty level is standard.
type PriorityLevel string

// The levels besides standard.
const (
	PriorityImportant PriorityLevel = "important"
	PriorityUrgent    PriorityLevel = "urgent"
)

// Priority is a first message's level and whether it asks its readers to
// acknowledge it (internal/chat/acknowledging). A reply has none: zero.
type Priority struct {
	Level      PriorityLevel
	RequestAck bool
}

// Check refuses an unknown level, and any priority on a reply.
func (p Priority) Check(reply bool) error {
	switch p.Level {
	case "", PriorityImportant, PriorityUrgent:
	default:
		return fmt.Errorf("%w: priority.level: standard, important or urgent", ErrInvalidInput)
	}
	if reply && p != (Priority{}) {
		return fmt.Errorf("%w: priority: only a thread's first message has one", ErrInvalidInput)
	}
	return nil
}

// AcknowledgementStore keeps who acknowledged a message; part of
// [Store]. What only internal/chat/acknowledging changes is in its own
// Store.
type AcknowledgementStore interface {
	// AcknowledgementsOf returns who acknowledged those of ids that have
	// any, the first first.
	AcknowledgementsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]Acknowledgement, error)
	DeleteAcknowledgementsOfMessage(ctx context.Context, messageID uuid.UUID) error
}

// Acknowledgement is one person's acknowledgement of a message that asks
// for it, and when.
type Acknowledgement struct {
	MessageID uuid.UUID
	UserID    uuid.UUID
	At        time.Time
	// WithdrawnAt is as Reaction.WithdrawnAt.
	WithdrawnAt time.Time
}

// withAcknowledgements adds who acknowledged to listed messages that ask
// for it and are not deleted.
func (s *Service) withAcknowledgements(ctx context.Context, views []MessageView) error {
	var ids []uuid.UUID
	for i := range views {
		if views[i].Priority.RequestAck && !views[i].Deleted() {
			views[i].Acknowledgements = []Acknowledgement{}
			ids = append(ids, views[i].ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	acks, err := s.store.AcknowledgementsOf(ctx, ids)
	if err != nil {
		return fmt.Errorf("acknowledgements: %w", err)
	}
	for i := range views {
		if a, ok := acks[views[i].ID]; ok {
			views[i].Acknowledgements = a
		}
	}
	return nil
}
