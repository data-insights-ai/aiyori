// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
)

// Env reads a module's settings through rho-kit's config.Parser, which
// collects every error, its own and a module's checks (Fail), so the start
// reports them together.
type Env struct {
	config.Parser
}

// Duration reads a positive duration such as 24h, fallback when unset.
func (e *Env) Duration(name string, fallback time.Duration) time.Duration {
	raw := config.Get(name, "")
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		e.Fail(redact.Safef("%s must be a positive duration such as 24h, got %q", name, raw))
	}
	return d
}

// List reads a comma-separated list, its items trimmed and the empty ones
// left out.
func (e *Env) List(name string) []string { return List(config.Get(name, "")) }

// List splits a comma-separated value, its items trimmed and the empty
// ones left out.
func List(value string) []string {
	var out []string
	for item := range strings.SplitSeq(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// Round is a background round of a module's queue: run handles what is
// due every interval until ctx ends; a failure is logged and the next
// round tries again, and a round that handled something says how much.
func Round(logger *slog.Logger, name string, every time.Duration, run func(context.Context) (int, error)) func(context.Context) error {
	return func(ctx context.Context) error {
		return Every(ctx, every, func(ctx context.Context) {
			handled, err := run(ctx)
			switch {
			case err != nil && ctx.Err() == nil:
				logger.LogAttrs(ctx, slog.LevelError, name, slog.Any("error", err))
			case handled > 0:
				logger.LogAttrs(ctx, slog.LevelInfo, name, slog.Int("handled", handled))
			}
		})
	}
}
