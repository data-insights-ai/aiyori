// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package cores

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	redisoauth "github.com/bds421/rho-kit/auth/oauth2/redis/v2"
	samlcache "github.com/bds421/rho-kit/auth/saml/v2/cache"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/data/cache/rediscache/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/oidc"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/saml"
)

// signOnStatePrefix keeps pending sign-ins, and the logout tokens and
// assertions seen, apart from the api's other keys.
const signOnStatePrefix = "aiyori:sign-on:"

// Back-channel logouts per LogoutWindow: LogoutAddressRate per client
// address before the token is checked, whatever provider the path names,
// so one address flooding with forged tokens is limited alone, and
// LogoutRate per provider of tokens that verified. The first is not below
// the second: a provider ending many sessions at once sends from one
// address and uses its whole budget. SAML answers per LogoutWindow:
// ACSAddressRate per client address before they are verified; a person
// signs in a few times a minute at most. The limit of anonymous requests per
// client address (limits.AddressRate) applies too; rho-kit bounds how often forged tokens fetch the provider's
// keys.
const (
	LogoutAddressLimiter = "sign-on-logouts-per-address"
	LogoutAddressRate    = 120
	LogoutLimiter        = "sign-on-logouts"
	LogoutRate           = 120
	ACSAddressLimiter    = "sign-on-saml-answers-per-address"
	ACSAddressRate       = 60
	LogoutWindow         = time.Minute
	// A provider whose keys cannot be fetched is warned of once per
	// LogoutWindow: while it lasts, every logout of it carries the cause.
	LogoutKeyWarningLimiter = "sign-on-logout-key-warnings"
	LogoutKeyWarningRate    = 1
)

// SignOnLimits are the limiters of single sign-on's anonymous calls.
type SignOnLimits struct {
	LogoutsPerAddress, LogoutsPerProvider, ACSPerAddress identity.Limiter
	// LogoutKeyWarnings bounds the warnings of a provider whose keys cannot
	// be fetched.
	LogoutKeyWarnings identity.Limiter
}

// SignOn is identity's single sign-on (docs/explanation/sign-on.md): rho-kit's OpenID
// Connect and SAML flows with their pending sign-ins, the logout tokens
// and the assertions they saw in Redis, and their calls through the
// egress guard, as an admin's integration's are (public https, and the
// listed internal hosts, ADR 0013); client secrets and service provider
// keys sealed with SECRETS_KEK; what an operator must fix, such as a
// provider whose keys cannot be fetched, logged to logger.
func SignOn(kek envelope.KEK, redis goredis.UniversalClient, client *egress.Client, limits SignOnLimits, logger *slog.Logger) ([]signon.Option, error) {
	states := redisoauth.New(redis, redisoauth.WithPrefix(signOnStatePrefix)).States()
	flow, err := oidc.New(states, client.Privileged())
	if err != nil {
		return nil, err
	}
	answers, err := rediscache.NewCache(redis, "sign-on-saml", rediscache.WithKeyPrefix(signOnStatePrefix))
	if err != nil {
		return nil, fmt.Errorf("saml store: %w", err)
	}
	store := samlcache.New(answers, "saml:")
	return []signon.Option{
		signon.WithFlow(flow, envelope.NewBox(kek, "aiyori/sign-on-client-secret")),
		signon.WithLogoutLimits(limits.LogoutsPerAddress, limits.LogoutsPerProvider),
		signon.WithLogger(logger, limits.LogoutKeyWarnings),
		signon.WithSAML(saml.New(store, store), fetchMetadata(client.Privileged()), limits.ACSPerAddress),
	}, nil
}

// fetchMetadata reads an identity provider's metadata through client,
// which bounds the answer's size and time.
func fetchMetadata(client *http.Client) signon.MetadataFetcher {
	return func(ctx context.Context, url string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, fmt.Errorf("metadata request: %w", err)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, egress.Blocked(err)
		}
		defer func() { _ = resp.Body.Close() }() // read to its end; nothing to report
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("metadata: status %d", resp.StatusCode)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("read the metadata: %w", err)
		}
		return body, nil
	}
}

// FetchPicture fetches a sign-on picture through client's egress rules
// for pictures (egress.Client.Picture).
func FetchPicture(client *egress.Client) pictures.FetchPicture {
	return func(ctx context.Context, address string) (pictures.AvatarUpload, error) {
		f, err := client.Picture(ctx, address)
		if err != nil {
			return pictures.AvatarUpload{}, err
		}
		return pictures.AvatarUpload{ContentType: f.ContentType, Body: f.Body}, nil
	}
}
