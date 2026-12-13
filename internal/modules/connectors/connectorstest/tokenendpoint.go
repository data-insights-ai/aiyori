// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
)

// TokenClient sends every token request of rho-kit's Connector to r's
// token endpoint, in memory.
func (r *Remote) TokenClient() oauth2.ConnectorOption {
	return oauth2.WithConnectorHTTPClient(&http.Client{Transport: tokenEndpoint{r}})
}

// tokenEndpoint answers the code grant with Remote.Tokens and the refresh
// grant with a token valid for an hour and a new refresh token; a
// refresh token used before revokes them all.
type tokenEndpoint struct{ r *Remote }

// RoundTrip implements http.RoundTripper.
func (e tokenEndpoint) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := req.ParseForm(); err != nil {
		return nil, err
	}
	r := e.r
	if req.PostForm.Get("grant_type") == "refresh_token" {
		if r.BeforeRefresh != nil {
			r.BeforeRefresh()
		}
		return r.refresh(req.PostForm)
	}
	if r.BeforeExchange != nil {
		r.BeforeExchange()
	}
	r.mu.Lock()
	r.Exchanged = append(r.Exchanged, req.PostForm)
	tokens, scope, err, refuse := r.Tokens, r.Scope, r.Err, r.RefuseExchange
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if refuse != "" {
		return tokenAnswer(http.StatusBadRequest, map[string]any{"error": refuse, "error_description": "the code secret-detail was redeemed before"})
	}
	answer := map[string]any{
		"access_token": tokens.Access, "token_type": "Bearer", "refresh_token": tokens.Refresh, "expires_in": expiresIn(tokens.Expiry),
	}
	if scope != "" {
		answer["scope"] = scope
	}
	return tokenAnswer(http.StatusOK, answer)
}

func (r *Remote) refresh(form url.Values) (*http.Response, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Refreshes = append(r.Refreshes, form)
	token := form.Get("refresh_token")
	if r.Err != nil {
		return nil, r.Err
	}
	if r.RefuseRefresh != 0 {
		return tokenAnswer(r.RefuseRefresh, map[string]any{"error": "invalid_grant"})
	}
	if r.used == nil {
		r.used = map[string]bool{}
	}
	if r.used[token] || r.Reused {
		r.Reused = true
		return tokenAnswer(http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
	}
	r.used[token] = true
	r.Refreshed++
	n := strconv.Itoa(r.Refreshed)
	return tokenAnswer(http.StatusOK, map[string]any{
		"access_token": "refreshed-" + n, "token_type": "Bearer", "refresh_token": "rotated-" + n, "expires_in": 3600,
	})
}

// expiresIn is expiry as the token endpoint says it, in seconds from now,
// which may be before now; 0 says nothing.
func expiresIn(expiry time.Time) int64 {
	if expiry.IsZero() {
		return 0
	}
	return int64(time.Until(expiry).Round(time.Second) / time.Second)
}

func tokenAnswer(status int, body map[string]any) (*http.Response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, errors.Join(errors.New("connectorstest: encode the token answer"), err)
	}
	return &http.Response{
		StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)),
	}, nil
}
