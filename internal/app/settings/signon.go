// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"context"
	"log/slog"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// SignOn is how often the SAML providers' metadata is fetched again
// (SAML_METADATA_INTERVAL), daily by default.
type SignOn struct {
	refreshEvery time.Duration
}

// LoadSignOn reads the sign-on settings, adding a malformed one to errs.
func LoadSignOn(errs *[]error) SignOn {
	return SignOn{refreshEvery: Duration("SAML_METADATA_INTERVAL", 24*time.Hour, errs)}
}

// RefreshMetadata fetches the SAML providers' metadata every interval
// until ctx ends, so a rotated certificate is trusted before its first
// answer arrives.
func (c SignOn) RefreshMetadata(logger *slog.Logger, signOn *signon.Service) func(context.Context) error {
	return func(ctx context.Context) error {
		return module.Every(ctx, c.refreshEvery, func(ctx context.Context) {
			if err := signOn.RefreshSAMLMetadata(ctx); err != nil && ctx.Err() == nil {
				logger.LogAttrs(ctx, slog.LevelWarn, "refresh SAML metadata", slog.Any("error", err))
			}
		})
	}
}
