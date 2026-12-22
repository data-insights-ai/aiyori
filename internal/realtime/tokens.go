// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/security/v2/jwtutil"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Tokens signs connection tokens; nil signer means realtime is off.
type Tokens struct {
	signer   *jwtutil.SigningProvider
	Now      func() time.Time
	lifetime time.Duration
}

// Issue signs a token for the caller. A session's token names it in
// sessionClaim, a key's token the key in keyClaim;
// a key limited to channels passes its channels on in ChannelsClaim. The
// expiry is rounded up to the second exp counts in, so a token lasts its
// lifetime at least and at most a second more; it lasts no longer than
// what the caller signed in with (p.Until, rounded down), so a connection
// ends when a session, key or guest's access does, as its refresh is
// refused, not up to a lifetime later. A grant gets none (errGrant).
func (t Tokens) Issue(ctx context.Context, p identity.Principal) (string, time.Time, error) {
	if p.ViaGrant() {
		return "", time.Time{}, errGrant
	}
	now := t.Now()
	expires := now.Add(t.lifetime)
	if rounded := expires.Truncate(time.Second); !rounded.Equal(expires) {
		expires = rounded.Add(time.Second)
	}
	if !p.Until.IsZero() && p.Until.Before(expires) {
		expires = p.Until.Truncate(time.Second)
	}
	claims := jwtutil.Claims{Subject: p.UserID.String(), IssuedAt: now.Unix(), ExpiresAt: expires.Unix()}
	if !p.ViaKey() {
		if p.SessionID == (uuid.UUID{}) {
			token, err := t.signer.SignContext(ctx, claims)
			return token, expires, err
		}
		token, err := t.signer.SignWithStringClaims(ctx, claims, map[string]string{sessionClaim: p.SessionID.String()})
		return token, expires, err
	}
	extra := map[string]string{keyClaim: p.KeyID.String()}
	if p.Limited() {
		ids := make([]string, len(p.Channels))
		for i, id := range p.Channels {
			ids[i] = id.String()
		}
		extra[ChannelsClaim] = strings.Join(ids, ",")
	}
	token, err := t.signer.SignWithStringClaims(ctx, claims, extra)
	return token, expires, err
}

// errGrant refuses a connected MCP tool: its access token is only for
// /api/v1/mcp (docs/explanation/mcp-oauth.md, RFC 8707), so it signs no realtime token, also
// not through call_api.
var errGrant = fmt.Errorf("%w: a connected MCP tool's access token gets no realtime token", identity.ErrForbidden)

// Handler answers getRealtimeToken.
type Handler struct{ Tokens Tokens }

// GetRealtimeToken implements api.StrictServerInterface.
func (h Handler) GetRealtimeToken(ctx context.Context, _ api.GetRealtimeTokenRequestObject) (api.GetRealtimeTokenResponseObject, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	token, expires, err := h.Tokens.Issue(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("sign realtime token: %w", err)
	}
	return api.GetRealtimeToken200JSONResponse{
		Body:    api.RealtimeToken{Token: token, ExpiresAt: expires},
		Headers: api.GetRealtimeToken200ResponseHeaders{CacheControl: "no-store"},
	}, nil
}

// Lifetime is how long a token these sign lasts.
func (t Tokens) Lifetime() time.Duration { return t.lifetime }
