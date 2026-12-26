// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// One update or removal of an applied template at a time: it claims the row
// before it reads any part, so that another is refused before it did anything
// (Applied.Claimed), and gives the row back however it ends.

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
)

// claimLasts is after how long a claim is one that nobody gave back, as
// the server stopped: far longer than any of them runs.
const claimLasts = 10 * time.Minute

// free refuses a while an update or a removal of it runs.
func (s *Service) free(a Applied) error {
	if a.Claimed.IsZero() || s.p.Now().Sub(a.Claimed) >= claimLasts {
		return nil
	}
	return fmt.Errorf("%w: another update or its removal is running", templates.ErrStale)
}

// claim is a, claimed for the caller's update or removal.
func (s *Service) claim(ctx context.Context, a Applied) (Applied, error) {
	if err := s.free(a); err != nil {
		return Applied{}, err
	}
	at := s.p.Now().UTC().Truncate(time.Microsecond) // as the row keeps it
	if err := s.p.Store.Claim(ctx, a, at); err != nil {
		return Applied{}, err
	}
	a.Claimed = at
	return a, nil
}

// release gives the row back as it was before what claimed it as a, with what undoing made of parts, also when the request was
// canceled.
func (s *Service) release(ctx context.Context, a Applied, parts []AppliedPart) {
	ctx = context.WithoutCancel(ctx)
	if err := s.p.Store.Release(ctx, a.ID, a.Claimed, parts); err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelError, "release an applied template", slog.String("id", a.ID.String()), slog.Any("error", err))
	}
}

// restored notes part as the row is to keep it once its writing was
// undone, which left its content or its time otherwise than they were. One
// a person edited before stays edited.
func (u *updating) restored(part AppliedPart) {
	for _, c := range u.changes {
		if c.state == StateChanged && c.part.ID == part.ID {
			u.undone = append(u.undone, part)
		}
	}
}

// WithRestored is parts with the hash and the time of those restored.
func WithRestored(parts, restored []AppliedPart) []AppliedPart {
	out := slices.Clone(parts)
	for _, r := range restored {
		for i := range out {
			if out[i].Kind == r.Kind && out[i].ID == r.ID {
				out[i].Hash, out[i].Written = r.Hash, r.Written
			}
		}
	}
	return out
}
