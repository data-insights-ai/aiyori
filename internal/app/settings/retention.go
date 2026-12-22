// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/identity/guests"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify/availability"
)

// Retention is how often the retention sweep runs and how long an
// assistant run names who asked for it (RETENTION_INTERVAL,
// ASSISTANT_RUN_RETENTION); the periods of messages and notifications
// are the workspace's policy (docs/adr/0016-retention-and-personal-data.md).
type Retention struct {
	sweepEvery   time.Duration
	RunRetention time.Duration
}

// LoadRetention reads the retention sweep's settings; a malformed one is
// appended to errs, so a role reports every wrong variable at once.
func LoadRetention(errs *[]error) Retention {
	return Retention{
		sweepEvery:   Duration("RETENTION_INTERVAL", time.Hour, errs),
		RunRetention: Duration("ASSISTANT_RUN_RETENTION", compliance.DefaultRunRetention, errs),
	}
}

// Sweep applies the retention policies every interval until ctx ends.
func (c Retention) Sweep(logger *slog.Logger, policies *compliance.Service) func(context.Context) error {
	return func(ctx context.Context) error {
		return module.Every(ctx, c.sweepEvery, func(ctx context.Context) {
			swept, err := policies.Sweep(ctx)
			if err != nil && ctx.Err() == nil {
				logger.LogAttrs(ctx, slog.LevelError, "retention sweep", slog.Any("error", err))
			}
			var attrs []slog.Attr
			for _, what := range slices.Sorted(maps.Keys(swept)) {
				if n := swept[what]; n > 0 {
					attrs = append(attrs, slog.Int(what, n))
				}
			}
			if len(attrs) > 0 {
				logger.LogAttrs(ctx, slog.LevelInfo, "retention sweep", attrs...)
			}
		})
	}
}

// Notify is how often do not disturb that turned on or off by
// itself is announced (NOTIFY_AVAILABILITY_INTERVAL).
type Notify struct {
	announceEvery time.Duration
}

// LoadNotify reads how often availability changes are announced; a
// malformed value is appended to errs.
func LoadNotify(errs *[]error) Notify {
	return Notify{announceEvery: Duration("NOTIFY_AVAILABILITY_INTERVAL", time.Minute, errs)}
}

// Announce tells everyone, every interval until ctx ends, whose do not
// disturb turned on or off by itself since the last run: a mark shown to
// others is at most one interval late.
func (c Notify) Announce(logger *slog.Logger, availabilities *availability.Service) func(context.Context) error {
	return func(ctx context.Context) error {
		since := time.Now().Add(-c.announceEvery)
		return module.Every(ctx, c.announceEvery, func(ctx context.Context) {
			next, err := availabilities.AnnounceAvailability(ctx, since)
			if err != nil && ctx.Err() == nil {
				logger.LogAttrs(ctx, slog.LevelError, "announce availability", slog.Any("error", err))
			}
			since = next
		})
	}
}

// SweepGuests disables, every retention interval until ctx ends, the
// guests whose access ended (docs/explanation/guests.md), every one of them in rounds;
// authentication refuses a guest past its end before that.
func (c Retention) SweepGuests(logger *slog.Logger, sweeper *guests.Service) func(context.Context) error {
	return c.sweep(logger, "guest sweep", "disabled", sweeper.DisableExpired)
}

// SweepOAuth deletes, every retention interval until ctx ends, the OAuth
// clients nobody granted, the requests and tokens over, and records the
// grants that ended by their end date (docs/explanation/mcp-oauth.md).
func (c Retention) SweepOAuth(logger *slog.Logger, server *oauth.Service) func(context.Context) error {
	return c.sweep(logger, "oauth sweep", "clients", server.Sweep)
}

// SweepAccess deletes, every retention interval until ctx ends, the
// sessions, API keys and invitations that ended records.KeptEnded ago.
func (c Retention) SweepAccess(logger *slog.Logger, sweeper *records.Service) func(context.Context) error {
	return c.sweep(logger, "ended access sweep", "deleted", sweeper.SweepEnded)
}

// sweep runs round every retention interval until ctx ends and logs it as
// msg: an error, or how many it handled as counted.
func (c Retention) sweep(logger *slog.Logger, msg, counted string, round func(context.Context) (int, error)) func(context.Context) error {
	return func(ctx context.Context) error {
		return module.Every(ctx, c.sweepEvery, func(ctx context.Context) {
			n, err := round(ctx)
			if err != nil && ctx.Err() == nil {
				logger.LogAttrs(ctx, slog.LevelError, msg, slog.Any("error", err))
			}
			if n > 0 {
				logger.LogAttrs(ctx, slog.LevelInfo, msg, slog.Int(counted, n))
			}
		})
	}
}
