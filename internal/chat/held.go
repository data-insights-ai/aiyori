// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"
)

// Hold is what one legal hold keeps (the holds module,
// docs/explanation/legal-holds.md): every message of its
// channels, and every message its custodians wrote or that was written in
// a direct conversation they are in, each only when written within
// [From, To); a zero bound is open.
type Hold struct {
	ID         uuid.UUID
	Channels   []uuid.UUID
	Custodians []uuid.UUID
	From, To   time.Time
}

// Covers reports whether the hold keeps m, written in c, whose members
// are members (only asked of a direct conversation). The postgres store's
// queries hold the same rule (heldCover in queries/holds.sql).
func (h Hold) Covers(m Message, c Channel, members []uuid.UUID) bool {
	if !h.From.IsZero() && m.CreatedAt.Before(h.From) || !h.To.IsZero() && !m.CreatedAt.Before(h.To) {
		return false
	}
	if slices.Contains(h.Channels, m.ChannelID) || slices.Contains(h.Custodians, m.AuthorID) {
		return true
	}
	return c.Kind == KindDirect && slices.ContainsFunc(members, func(id uuid.UUID) bool { return slices.Contains(h.Custodians, id) })
}

// Held are the holds in force.
type Held []Hold

// Covers reports whether any hold keeps m.
func (h Held) Covers(m Message, c Channel, members []uuid.UUID) bool {
	return slices.ContainsFunc(h, func(one Hold) bool { return one.Covers(m, c, members) })
}

// Holds names the holds in force; the holds module implements it. Chat
// asks it inside every transaction that removes messages for good, after
// HoldStore.LockHolds, so a hold that committed is never missed.
type Holds interface {
	Held(ctx context.Context) (Held, error)
}

// noHolds holds nothing, the default without the holds module.
type noHolds struct{}

func (noHolds) Held(context.Context) (Held, error) { return nil, nil }

// SetHolds lets chat keep what legal holds cover; every role that removes
// messages sets it before it serves (Check).
func (s *Service) SetHolds(h Holds) { s.records.holds = h }

// HoldsLock is the name of the advisory lock that orders changes of the
// holds against chat's removals: a removal takes it shared
// (HoldStore.LockHolds) before it reads the holds, the holds module takes
// it exclusively to change them, so a removal that read the holds before
// a change commits ends before that change does.
const HoldsLock = "chat.holds"

// HoldStore is what keeping messages for legal holds needs of the store.
type HoldStore interface {
	// LockHolds takes HoldsLock shared until the transaction ends.
	LockHolds(ctx context.Context) error
	// Covered reports whether held keeps the message.
	Covered(ctx context.Context, messageID uuid.UUID, held Held) (bool, error)
	// KeepDeleted keeps a message's versions for the holds before its
	// deletion removes them, its files from the purge, and moves its
	// reactions, acknowledgements and answers out of the chat for the
	// holds, naming who deleted it and when.
	KeepDeleted(ctx context.Context, messageID, by uuid.UUID, at time.Time) error
}

// HeldNow locks the holds in tx and reads them: inside the transaction of
// a removal, so a hold committed before it is seen and a change of the
// holds waits for it (HoldsLock).
func (k Kernel) HeldNow(ctx context.Context, tx Store) (Held, error) {
	if err := tx.LockHolds(ctx); err != nil {
		return nil, err
	}
	return k.s.records.holds.Held(ctx)
}

// checkHolds is Check's part for the Holds port.
func (s *Service) checkHolds() error {
	if s.records.holds == nil {
		return errors.New("chat: the Holds port is nil")
	}
	return nil
}

// Held reads the holds in force without the lock, for a caller that holds
// HoldsLock in a transaction of its own (a module's, records.HeldAmong).
func (k Kernel) Held(ctx context.Context) (Held, error) { return k.s.records.holds.Held(ctx) }

// CoveredNow reports, in tx under the holds' lock (HeldNow), whether a
// hold covers the message.
func (k Kernel) CoveredNow(ctx context.Context, tx HoldStore, messageID uuid.UUID) (bool, error) {
	if err := tx.LockHolds(ctx); err != nil {
		return false, err
	}
	held, err := k.s.records.holds.Held(ctx)
	if err != nil || len(held) == 0 {
		return false, err
	}
	return tx.Covered(ctx, messageID, held)
}

// ErrAttached refuses deleting a message something of a module lives by: a
// document, which is deleted itself and takes its message with it
// (docs/adr/0038-documents.md). It is an ErrConflict.
var ErrAttached = fmt.Errorf("%w: a document belongs to the message; delete the document", ErrConflict)

// Attached is what modules keep that lives by a message; the documents
// module implements it. It is optional: without the module nothing does.
type Attached interface {
	// To reports whether something lives by the message, as the
	// transaction in ctx sees it.
	To(ctx context.Context, messageID uuid.UUID) (bool, error)
	// Among lists those of ids something lives by, or that stay with it:
	// retention and a visitor's erasure leave them, with their threads, to
	// the module, which removes them with it.
	Among(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

type noAttached struct{}

func (noAttached) To(context.Context, uuid.UUID) (bool, error) { return false, nil }

func (noAttached) Among(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

// SetAttached makes the service ask a before a message is deleted.
// internal/app calls it from its table of core ports, before the role
// serves.
func (s *Service) SetAttached(a Attached) { s.attached = a }

// CheckAttached is ErrAttached while something lives by the message.
func (k Kernel) CheckAttached(ctx context.Context, messageID uuid.UUID) error {
	lives, err := k.s.attached.To(ctx, messageID)
	if err != nil {
		return fmt.Errorf("chat: what lives by the message: %w", err)
	}
	if lives {
		return ErrAttached
	}
	return nil
}

// AttachedAmong lists those of ids something of a module lives by.
func (k Kernel) AttachedAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	out, err := k.s.attached.Among(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("chat: what lives by the messages: %w", err)
	}
	return out, nil
}
