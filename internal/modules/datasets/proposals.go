// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// WaitingWrites lists up to limit first writes that wait for the caller's
// yes: in channels where they may post, into data sets whose rows they
// read; of one channel unless it is zero, the oldest first, behind the
// cursor.
func (s *Service) WaitingWrites(ctx context.Context, channelID uuid.UUID, afterAt time.Time, after uuid.UUID, limit int) ([]Waiting, error) {
	var out []Waiting
	for len(out) < limit {
		page, err := s.store.Pending(ctx, channelID, afterAt, after, limit)
		if err != nil {
			return nil, err
		}
		for _, w := range page {
			ok, err := s.decides(ctx, w)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, w)
			}
		}
		if len(page) < limit {
			break
		}
		afterAt, after = page[len(page)-1].At, page[len(page)-1].ID
	}
	return out[:min(limit, len(out))], nil
}

// WaitingWrite is one the caller decides; ErrNotFound for any other.
func (s *Service) WaitingWrite(ctx context.Context, id uuid.UUID) (Waiting, error) {
	w, err := s.store.PendingByID(ctx, id)
	if err != nil {
		return Waiting{}, err
	}
	ok, err := s.decides(ctx, w)
	if err == nil && !ok {
		err = ErrNotFound
	}
	return w, err
}

// decides reports whether the caller is a person who may write into the
// data set, and a run still waits with the write: accepting it is letting
// these rows in.
func (s *Service) decides(ctx context.Context, w Waiting) (bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return false, err
	}
	if !p.Reaches(w.ChannelID) {
		return false, nil
	}
	_, err = s.fillable(ctx, p, w.DataSetID)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrConflict) || chat.Unreadable(err) || errors.Is(err, chat.ErrConflict) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	kinds, err := s.accounts.Kinds(ctx, []uuid.UUID{p.UserID})
	if err != nil || kinds[p.UserID] != identity.KindPerson {
		return false, err
	}
	return s.waits(ctx, w.ID)
}

// Decide accepts or rejects a workflow's first write. Accepted, the step
// writes it and later ones of the same columns go through; rejected, the
// step fails.
func (s *Service) Decide(ctx context.Context, id uuid.UUID, accepted bool) error {
	w, err := s.WaitingWrite(ctx, id)
	if err != nil {
		return err
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		d, f, err := s.lockWaiting(ctx, tx, w)
		if err != nil {
			return err
		}
		// Accepted too: the step may still not write them.
		if err := s.keepWaiting(ctx, tx, d, f); err != nil {
			return err
		}
		found, err := tx.Decide(ctx, id, accepted)
		if err != nil {
			return err
		}
		if !found {
			return ErrNotFound
		}
		return tx.Emit(ctx, Event{ChannelID: w.ChannelID})
	})
	if err != nil || s.workflows == nil {
		return err
	}
	// The step looks again by itself, later, should this wake be lost.
	return s.workflows.WriteDecided(ctx, id)
}
