// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package browser opens a signon.Browser as the HTTP exchange it holds,
// for the flow adapters (oidc, saml), which set and read their binding
// cookies through it.
package browser

import (
	"context"
	"errors"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// Exchange is what a signon.Browser holds: the request and its response.
// httpapi's value has these methods; matching them by shape keeps the
// adapters apart.
type Exchange interface {
	ResponseWriter() http.ResponseWriter
	Request() *http.Request
}

// ErrNoExchange is returned for a browser that holds no HTTP exchange.
var ErrNoExchange = errors.New("signon: the browser holds no HTTP exchange")

// Open returns the exchange's response and its request under ctx.
func Open(ctx context.Context, b signon.Browser) (http.ResponseWriter, *http.Request, error) {
	e, ok := b.(Exchange)
	if !ok {
		return nil, nil, ErrNoExchange
	}
	return e.ResponseWriter(), e.Request().WithContext(ctx), nil
}
