// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// maxDiscarded bounds an answer read only to be discarded: a challenge's
// or a revocation's.
const maxDiscarded = 256 << 10

// Authorization implements connectors.Remote. It asks the server first,
// for the metadata URL its challenge names, then at the well-known
// places (RFC 9728), and then its authorization server (RFC 8414 or
// OpenID discovery). A server without protected resource metadata, or an
// authorization server without PKCE S256, is refused: MCP 2025-11-25 and
// later require both.
func (c *Client) Authorization(ctx context.Context, server string) (connectors.Authorization, error) {
	prm, err := c.resourceMetadata(ctx, server)
	if err != nil {
		return connectors.Authorization{}, err
	}
	asm, err := auth.GetAuthServerMetadata(ctx, prm.AuthorizationServers[0], c.http)
	if err != nil || asm == nil {
		return connectors.Authorization{}, fmt.Errorf("mcp: authorization server metadata: %w", errors.Join(err, errors.New("none found")))
	}
	if !slices.Contains(asm.CodeChallengeMethodsSupported, "S256") {
		return connectors.Authorization{}, errors.New("mcp: the authorization server does not support PKCE S256")
	}
	return connectors.Authorization{
		Issuer: asm.Issuer, AuthorizationEndpoint: asm.AuthorizationEndpoint, TokenEndpoint: asm.TokenEndpoint,
		RevocationEndpoint: asm.RevocationEndpoint, Resource: prm.Resource,
		Scopes: prm.ScopesSupported, IssParameter: asm.AuthorizationResponseIssParameterSupported,
		MetadataDocuments: asm.ClientIDMetadataDocumentSupported,
	}, nil
}

func (c *Client) resourceMetadata(ctx context.Context, server string) (*oauthex.ProtectedResourceMetadata, error) {
	u, err := url.Parse(server)
	if err != nil {
		return nil, err
	}
	var candidates []string
	if challenged := c.challenge(ctx, server); challenged != "" {
		candidates = append(candidates, challenged)
	}
	at := *u
	at.RawQuery = ""
	at.Path = "/.well-known/oauth-protected-resource/" + strings.TrimLeft(u.Path, "/")
	candidates = append(candidates, at.String())
	for _, candidate := range candidates {
		prm, err := oauthex.GetProtectedResourceMetadata(ctx, candidate, server, c.http)
		if err == nil && prm != nil && len(prm.AuthorizationServers) > 0 {
			return prm, nil
		}
	}
	return nil, errors.New("mcp: no protected resource metadata for the server")
}

// challenge asks the server without a token and reads the metadata URL
// its 401 names, if any.
func (c *Client) challenge(ctx context.Context, server string) string {
	body := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server, body)
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }() // read to a bound; nothing to report
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDiscarded))
	if resp.StatusCode != http.StatusUnauthorized {
		return ""
	}
	challenges, err := oauthex.ParseWWWAuthenticate(resp.Header.Values("WWW-Authenticate"))
	if err != nil {
		return ""
	}
	for _, ch := range challenges {
		if ch.Scheme == "bearer" && ch.Params["resource_metadata"] != "" {
			return ch.Params["resource_metadata"]
		}
	}
	return ""
}

// Revoke implements connectors.Remote: a public client's revocation
// request (RFC 7009) for a refresh token, or an access token when the
// connection holds no refresh token.
func (c *Client) Revoke(ctx context.Context, conn connectors.Connection, token string) error {
	form := url.Values{"token": {token}, "client_id": {conn.ClientID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, conn.RevocationEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("mcp: revocation endpoint: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("mcp: revocation endpoint: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // read to a bound; nothing to report
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDiscarded))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("mcp: revocation endpoint answered %d", resp.StatusCode)
	}
	return nil
}
