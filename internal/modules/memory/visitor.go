// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// WithDemo is demo mode (DEMO_MODE): an entry records who proposed,
// requested and confirmed it but not who edited it, so a person changes,
// or confirms with edits of text or owner, only entries proposed by or
// for them, which their erasure removes.
func WithDemo() Option { return func(s *Service) { s.demo = true } }

// RefuseOthersInDemo refuses, in demo mode, a change of an entry not
// proposed by or for p.
func (s *Service) RefuseOthersInDemo(p identity.Principal, e Entry) error {
	if s.demo && e.ProposedBy != p.UserID && e.RequestedBy != p.UserID {
		return fmt.Errorf("%w: on a demo instance one changes only entries proposed by or for oneself", ErrForbidden)
	}
	return nil
}

// EraseVisitor deletes, for a demo visitor's erasure, the entries
// proposed by or for the visitor, those of the messages the erasure
// removes and every entry of the channels the visitor created, which
// ErasePerson would keep. Others' entries the visitor only confirmed or
// owns stay; ErasePerson, which runs after, drops its id and reminder. Each
// channel is told (channel-entries.changed), and an action item's
// reminder goes. What a legal hold covers of them is kept for it (Keep).
// It runs before chat removes the messages and the account's deletion
// drops the ids; it checks no caller.
func (s *Service) EraseVisitor(ctx context.Context, visitorID uuid.UUID, messages, channels []uuid.UUID) error {
	var gone []Entry
	err := s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		var err error
		if gone, err = tx.DeleteVisitorEntries(ctx, visitorID, messages, channels); err != nil {
			return err
		}
		tellChannels(events, gone)
		return s.Keep(ctx, tx, uuid.UUID{}, true, gone...)
	})
	if err != nil {
		return err
	}
	for _, e := range gone {
		s.DropReminder(ctx, e)
	}
	return nil
}
