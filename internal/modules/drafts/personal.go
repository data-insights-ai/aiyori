// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drafts

import (
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"
)

// AllOf is every draft of the person with its full text, for their
// export. It checks no caller: compliance asks.
func (s *Service) AllOf(ctx context.Context, userID uuid.UUID) ([]Draft, error) {
	d, err := s.store.AllOf(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("read personal data: %w", err)
	}
	return d, nil
}

// DeleteAllOf deletes the person's drafts with their account.
func (s *Service) DeleteAllOf(ctx context.Context, userID uuid.UUID) error {
	if err := s.store.ErasePerson(ctx, userID); err != nil {
		return fmt.Errorf("erase personal data: %w", err)
	}
	return nil
}

// Summary is what the sidebar shows of a person's drafts without listing
// them.
type Summary struct {
	Drafts   int
	Channels []uuid.UUID
}

// SummaryOf counts the caller's drafts and names the channels with one, in
// it or in one of its threads; a key limited to channels sees those in
// them.
func (s *Service) SummaryOf(ctx context.Context) (Summary, error) {
	p, err := caller(ctx)
	if err != nil {
		return Summary{}, err
	}
	return s.store.Summary(ctx, p.UserID, p.Channels)
}

// DefaultMaxAge is how long a draft is kept after it was last saved,
// unless the configuration says otherwise (DRAFT_MAX_AGE): a draft is
// personal data, and one untouched for three months is forgotten.
const DefaultMaxAge = 90 * 24 * time.Hour

// expireBatch is how many drafts one transaction of Expire deletes.
const expireBatch = 500

// Expire deletes the drafts last saved more than maxAge ago, a batch at a
// time, tells each person's tabs (drafts.changed), and returns how many
// went (docs/adr/0016-retention-and-personal-data.md). It checks no
// caller: the retention sweep runs it.
func (s *Service) Expire(ctx context.Context, maxAge time.Duration) (int, error) {
	before := s.now().Add(-maxAge)
	total := 0
	for {
		var n int
		err := s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
			gone, err := tx.DeleteDraftsBefore(ctx, before, expireBatch)
			n = len(gone)
			for _, ev := range gone {
				if !slices.Contains(events.events, ev) {
					events.add(ev)
				}
			}
			return err
		})
		total += n
		if err != nil || n < expireBatch {
			return total, err
		}
	}
}
