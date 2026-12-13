// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package account

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
)

// AppendEntry adds an encrypted entry to the caller's backup, once they
// have set up their keys, under the backup key of generation, which must
// be the current one (ErrConflict: another device rotated it) or the next,
// by the renewal a browser session started (StartRenewal) and only in a
// browser session: an API key or another renewal writes nothing there.
// Entries of the next generation are kept before the wraps switch to it
// (Rotate), so no moment leaves a backup key without its entries. An entry
// with the same dedupe key in the generation is kept once: the one there
// is the answer. A generation keeps at most MaxEntries (ErrFull), each
// counted apart, so pending entries count toward no other.
func (s *Service) AppendEntry(ctx context.Context, data, dedupe []byte, generation int64, renewal *uuid.UUID) (Entry, error) {
	p, err := encryption.Caller(ctx)
	if err != nil {
		return Entry{}, err
	}
	if err := encryption.Bytes("data", data, MaxEntry); err != nil {
		return Entry{}, err
	}
	if len(dedupe) != DedupeSize {
		return Entry{}, fmt.Errorf("%w: dedupe: %d bytes", encryption.ErrInvalidInput, DedupeSize)
	}
	e := Entry{ID: uuid.NewV7(), UserID: p.UserID, Generation: generation, Dedupe: dedupe, Data: data, CreatedAt: s.now()}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		k, err := tx.LockKeys(ctx, p.UserID, false)
		if err != nil {
			return err
		}
		if err := pending(ctx, k, generation, renewal); err != nil {
			return err
		}
		if was, err := tx.EntryByDedupe(ctx, p.UserID, generation, dedupe); err == nil {
			e = was
			return nil
		} else if !errors.Is(err, encryption.ErrNotFound) {
			return err
		}
		n, err := tx.CountEntries(ctx, p.UserID, generation)
		if err != nil {
			return err
		}
		if n >= MaxEntries {
			return fmt.Errorf("%w: a backup keeps at most %d entries", encryption.ErrFull, MaxEntries)
		}
		return tx.AppendEntry(ctx, e)
	})
	return e, err
}

// pending refuses an entry of a generation other than the current one,
// unless it is the next by the renewal started, in a browser session.
func pending(ctx context.Context, k Keys, generation int64, renewal *uuid.UUID) error {
	if generation == k.Generation {
		return nil
	}
	if generation != k.Generation+1 {
		return fmt.Errorf("%w: generation: the backup key is of generation %d", encryption.ErrConflict, k.Generation)
	}
	if _, err := inSession(ctx); err != nil {
		return err
	}
	if renewal == nil || k.Renewal == nil || *renewal != *k.Renewal {
		return fmt.Errorf("%w: renewal: not the renewal of the backup key that runs", encryption.ErrConflict)
	}
	return nil
}

// PruneEntries deletes the caller's entries of generations before the
// current one, once their browser stored them again under it. It needs a
// browser session, as rotating does.
func (s *Service) PruneEntries(ctx context.Context, before int64) (int, error) {
	p, err := inSession(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	return n, s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		k, err := tx.Keys(ctx, p.UserID)
		if err != nil {
			return err
		}
		if before < 1 || before > k.Generation {
			return fmt.Errorf("%w: before: 1 to the current generation, %d", encryption.ErrInvalidInput, k.Generation)
		}
		n, err = tx.PruneEntries(ctx, p.UserID, before)
		return err
	})
}

// MaxEntryPage is the most entries one page lists.
const MaxEntryPage = 100

// Entries lists the caller's backup entries, oldest first, after the
// entry after (the zero UUID from the start).
func (s *Service) Entries(ctx context.Context, after uuid.UUID, limit int) ([]Entry, error) {
	p, err := encryption.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > MaxEntryPage {
		limit = MaxEntryPage
	}
	return s.store.Entries(ctx, p.UserID, after, limit)
}

// ExportOf is a person's keys and how many backup entries they keep, for
// their export, which shows no key nor entry. It checks no caller:
// compliance asks.
func (s *Service) ExportOf(ctx context.Context, userID uuid.UUID) (Keys, int, error) {
	k, err := s.store.Keys(ctx, userID)
	if err != nil {
		return Keys{}, 0, err
	}
	n, err := s.store.CountEntries(ctx, userID, -1)
	return k, n, err
}

// Erase deletes a person's keys and backup with their account.
func (s *Service) Erase(ctx context.Context, userID uuid.UUID) error {
	return s.store.EraseKeys(ctx, userID)
}
