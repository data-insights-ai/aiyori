// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// Holds is chat's answer on what the legal holds in force keep
// (docs/explanation/legal-holds.md); chat's records.Service is one. Both
// are asked under chat.HoldsLock (Store.LockHolds).
type Holds interface {
	// HeldAmong lists which of the messages a hold keeps.
	HeldAmong(ctx context.Context, messages []uuid.UUID) ([]uuid.UUID, error)
	// HeldScope is the conversations and people the holds name.
	HeldScope(ctx context.Context) (records.HeldScope, error)
}

// KeptEntry is what an entry was before a change or a removal, kept
// because a legal hold covered it. The channel's readers see nothing of
// it; the hold's export shows it beside the entry.
type KeptEntry struct {
	ID    uuid.UUID
	Entry Entry
	// At is when it was replaced or removed, By who did; zero for a removal
	// nobody asked for by name, as the entry went with its message.
	At      time.Time
	By      uuid.UUID
	Removed bool
}

// KeptFilter narrows the kept entries to those of a channel or those that
// name a person, as who changed them too; zero values keep all.
type KeptFilter struct {
	Channel uuid.UUID
	Person  uuid.UUID
}

// People are the accounts e names; zero ids for none.
func (e Entry) People() []uuid.UUID {
	return []uuid.UUID{e.OwnerID, e.ProposedBy, e.RequestedBy, e.ConfirmedBy}
}

// errNoHolds is a change or removal without chat's answer on holds: it
// does nothing rather than lose what a hold may keep.
var errNoHolds = errors.New("memory: no answer on legal holds (WithHolds)")

// Coverage is what a hold, or all in force, covers of the record.
type Coverage struct {
	// Messages are the covered messages of the entries it was asked for.
	Messages []uuid.UUID
	Scope    records.HeldScope
	// From and To bound, by when the message was written, what it covers
	// of an entry for its conversation or its people; zero for no bound, as
	// for all holds in force together, which keeps more rather than less.
	From, To time.Time
}

// Covers reports whether an entry is held: its message is, a custodian
// proposed, asked for or confirmed it, or its message was deleted and the
// conversation is one a hold names or a custodian's direct one.
func (c Coverage) Covers(e Entry) bool {
	unlinked := e.MessageID == (uuid.UUID{})
	if !unlinked && slices.Contains(c.Messages, e.MessageID) {
		return true
	}
	if !c.From.IsZero() && e.MessageAt.Before(c.From) || !c.To.IsZero() && !e.MessageAt.Before(c.To) {
		return false
	}
	if unlinked && slices.Contains(c.Scope.Channels, e.ChannelID) {
		return true
	}
	return slices.ContainsFunc([]uuid.UUID{e.ProposedBy, e.RequestedBy, e.ConfirmedBy}, func(id uuid.UUID) bool {
		return id != (uuid.UUID{}) && slices.Contains(c.Scope.Custodians, id)
	})
}

// MessagesOf are the messages es come from, each once.
func MessagesOf(es []Entry) []uuid.UUID {
	var out []uuid.UUID
	for _, e := range es {
		if e.MessageID != (uuid.UUID{}) {
			out = append(out, e.MessageID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return slices.Compact(out)
}

// coverage is what the holds in force cover of es; the caller took the
// lock (LockHolds) before it read them.
func (s *Service) coverage(ctx context.Context, es []Entry) (Coverage, error) {
	if len(es) == 0 {
		return Coverage{}, nil
	}
	if s.holds == nil {
		return Coverage{}, errNoHolds
	}
	scope, err := s.holds.HeldScope(ctx)
	if err != nil {
		return Coverage{}, err
	}
	if len(scope.Channels) == 0 && len(scope.Custodians) == 0 {
		return Coverage{}, nil // no hold is in force
	}
	held, err := s.holds.HeldAmong(ctx, MessagesOf(es))
	return Coverage{Messages: held, Scope: scope}, err
}

// unheld are the ids of those of es no hold covers, which a removal takes.
func (s *Service) unheld(ctx context.Context, es []Entry) ([]uuid.UUID, error) {
	c, err := s.coverage(ctx, es)
	if err != nil {
		return nil, err
	}
	free := []uuid.UUID{}
	for _, e := range es {
		if !c.Covers(e) {
			free = append(free, e.ID)
		}
	}
	return free, nil
}

// Keep keeps those of es a legal hold covers as they were before by
// changed or removed them, in the transaction of the change, which took
// the lock (LockHolds) first. The change goes on as without a hold, so
// nobody learns of one from the record.
func (s *Service) Keep(ctx context.Context, tx Store, by uuid.UUID, removed bool, es ...Entry) error {
	c, err := s.coverage(ctx, es)
	if err != nil {
		return err
	}
	for _, e := range es {
		if !c.Covers(e) {
			continue
		}
		if err := tx.InsertKept(ctx, KeptEntry{ID: uuid.NewV7(), Entry: e, At: s.p.Now(), By: by, Removed: removed}); err != nil {
			return err
		}
	}
	return nil
}

// keepUnlinked prepares a deleted message's entries for losing it: held
// says that a hold keeps the message and so all of them as they are;
// otherwise it keeps what a hold covers of them for its people.
func (s *Service) keepUnlinked(ctx context.Context, tx Store, messageID uuid.UUID, linked []Entry) (held bool, err error) {
	c, err := s.coverage(ctx, linked)
	if err != nil || slices.Contains(c.Messages, messageID) {
		return true, err
	}
	for _, e := range linked {
		// Without a person's decision a proposal goes with its message.
		if err := s.Keep(ctx, tx, uuid.UUID{}, !e.InEffect(), e); err != nil {
			return false, err
		}
	}
	return false, nil
}

// releaseBatch is how many kept entries ReleaseKept checks at once.
const releaseBatch = 500

// ReleaseKept removes the kept entries no hold covers any more; the
// retention sweep runs it. It checks no caller; compliance does.
func (s *Service) ReleaseKept(ctx context.Context) error {
	for after := (uuid.UUID{}); ; {
		var page []KeptEntry
		err := s.InTx(ctx, func(ctx context.Context, tx Store, _ *Emitter) error {
			if err := tx.LockHolds(ctx); err != nil {
				return err
			}
			var err error
			if page, err = tx.KeptEntries(ctx, KeptFilter{}, after, releaseBatch); err != nil {
				return err
			}
			_, err = s.release(ctx, tx, page)
			return err
		})
		if err != nil || len(page) < releaseBatch {
			return err
		}
		after = page[len(page)-1].ID
	}
}

// release removes those of page no hold covers and returns how many stay.
func (s *Service) release(ctx context.Context, tx Store, page []KeptEntry) (int, error) {
	es := make([]Entry, len(page))
	for i, k := range page {
		es[i] = k.Entry
	}
	c, err := s.coverage(ctx, es)
	if err != nil {
		return 0, err
	}
	var free []uuid.UUID
	for _, k := range page {
		if !c.Covers(k.Entry) {
			free = append(free, k.ID)
		}
	}
	if len(free) == 0 {
		return len(page), nil
	}
	return len(page) - len(free), tx.DeleteKept(ctx, free)
}

// releaseOf removes the kept entries that name person and no hold covers,
// and returns how many stay; in tx, which holds the lock.
func (s *Service) releaseOf(ctx context.Context, tx Store, person uuid.UUID) (int, error) {
	stay := 0
	for after := (uuid.UUID{}); ; {
		page, err := tx.KeptEntries(ctx, KeptFilter{Person: person}, after, releaseBatch)
		if err != nil {
			return 0, err
		}
		n, err := s.release(ctx, tx, page)
		stay += n
		if err != nil || len(page) < releaseBatch {
			return stay, err
		}
		after = page[len(page)-1].ID
	}
}
