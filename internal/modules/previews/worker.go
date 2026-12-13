// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previews

import (
	"context"
	"errors"
	"log/slog"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/resilience/v2/retry"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// The worker's bounds: a claim leases one fetch (which the fetcher ends
// after its own timeout), a round claims at most batch, on lanes at once.
const (
	lease = time.Minute
	batch = 20
	lanes = 4
)

// attempts is when a link is tried again: three tries in all, a minute
// apart; a page that answered 4xx or has nothing to show is not.
var attempts = retry.Policy{MaxRetries: 2, BaseDelay: time.Minute, MaxDelay: time.Minute, Factor: 1}

// rulesRetry is when a link is tried again whose switches could not be
// read.
const rulesRetry = time.Minute

// Run fetches due previews until ctx ends: at once when wake fires (a post
// or edit queued one), else every interval, which also catches retries
// and those whose lease ran out because a worker stopped. While the
// module is switched off it fetches nothing (module.Open).
func (s *Service) Run(ctx context.Context, logger *slog.Logger, interval time.Duration, wake <-chan struct{}) error {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		for module.Open(ctx) {
			n, err := s.Drain(ctx)
			if err != nil {
				logger.LogAttrs(ctx, slog.LevelError, "link previews failed", slog.Any("error", err))
			}
			if err != nil || n == 0 {
				break
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case <-wake:
		}
	}
}

// Drain is one round (egress.InTurns): up to batch due previews on lanes
// at once, never two of one channel at once, so one channel's slow links
// hold one lane. Each is claimed alone, with a lease for one fetch, so two
// api instances never fetch the same link at once. It returns how many it
// took.
func (s *Service) Drain(ctx context.Context) (int, error) {
	turns := egress.Turns{Lanes: lanes, Batch: batch, Lease: lease, Now: s.p.Now}
	return egress.InTurns(ctx, turns, func(d Due) uuid.UUID { return d.ChannelID }, s.p.Store.Claim, s.fetch, s.finish)
}

// outcome is a fetch's result: a preview, a retry or the end.
type outcome struct {
	state   State
	preview chat.LinkPreview
	next    *time.Time
}

// fetch fetches d's preview, unless the workspace, the channel, the
// author or the origin of a relayed copy turned previews off since it
// was queued. When the switches cannot be read it fetches nothing and
// tries again after rulesRetry: a switch that is off must hold.
func (s *Service) fetch(ctx context.Context, d Due) outcome {
	on, err := s.fetches(ctx, d.MessageID)
	switch {
	case err != nil:
		return outcome{state: Pending, next: new(s.p.Now().Add(rulesRetry))}
	case !on:
		return outcome{state: Failed}
	}
	preview, status, err := s.p.Fetcher.Fetch(ctx, d.URL)
	switch {
	case err == nil:
		preview.Position, preview.URL = d.Position, d.URL
		return outcome{state: Ready, preview: preview}
	case errors.Is(err, ErrNoPreview):
		return outcome{state: Failed}
	}
	delay, again := attempts.AfterHTTP(d.Attempts, status, err)
	if !again {
		return outcome{state: Failed}
	}
	return outcome{state: Pending, next: new(s.p.Now().Add(delay))}
}

// finish stores the outcome while the lease holds, and tells the channel
// when a preview is ready. A message deleted or edited meanwhile took the
// row with it: nothing is stored.
func (s *Service) finish(ctx context.Context, d Due, o outcome, until time.Time) error {
	d.Lease = until
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		stored, err := tx.Finish(ctx, d, o.state, o.preview, o.next)
		switch {
		case err != nil:
			return err
		case !stored:
			return batchworker.ErrLeaseLost
		case o.state == Ready:
			return tx.Emit(ctx, previewed(d.ChannelID, d.MessageID, d.ThreadRootID))
		}
		return nil
	})
}
