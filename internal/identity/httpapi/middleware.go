// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ErrForeignOrigin: a request that changes something came from another site.
var ErrForeignOrigin = errors.New("identity: request from a foreign origin")

type userAgentKey struct{}

func userAgent(ctx context.Context) string {
	ua, _ := ctx.Value(userAgentKey{}).(string)
	return ua
}

// Authenticate puts the caller into the request context.
//
//   - With an Authorization header, the API key is the only credential: a
//     wrong one is answered 401, and the cookie is not read. No Origin is
//     needed, because a browser does not send the header on its own to
//     another site.
//   - Otherwise the session cookie decides; without a valid one the request
//     goes on as anonymous, and the service refuses what needs a caller.
//     A cookie of a session that has ended (idle, revoked, a guest's or a
//     demo visit's end) is removed, so the browser sends it at most once
//     more: it still carries its first expiry.
//     Requests that change something must come from the web app's origin:
//     with SameSite=Strict this stops cross-site request forgery, the
//     sign-in included (docs/explanation/security.md).
func Authenticate(service *identity.Service, origin string, problem func(http.ResponseWriter, *http.Request, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), userAgentKey{}, r.UserAgent())
			var p identity.Principal
			var err error
			if header := r.Header.Get("Authorization"); header != "" {
				p, err = byKey(ctx, service, header, r.Header.Get(identity.OwnerAccessHeader), r.URL.Path)
				// Checked where the agent reads as no member (ADR 0040).
				p.Invocation = r.Header.Get(identity.InvocationHeader)
			} else {
				p, err = bySession(ctx, service, r, origin)
			}
			switch {
			case errors.Is(err, errSessionEnded):
				http.SetCookie(w, clearedCookie())
			case err != nil:
				problem(w, r, err)
				return
			case p.UserID != uuid.UUID{}:
				ctx = identity.WithPrincipal(ctx, p)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// byKey is the caller of an API key or, at the MCP endpoint only, of an
// OAuth access token (docs/explanation/mcp-oauth.md): the endpoint calls the operations behind
// the middleware with the token's caller, while REST, A2A, AG-UI and the
// realtime socket refuse the token here, as its audience is the MCP
// endpoint alone. handle is the owner access a call reads for the
// grant's owner with (identity.OwnerAccessHeader), empty for none.
func byKey(ctx context.Context, service *identity.Service, header, handle, path string) (identity.Principal, error) {
	token, ok := strings.CutPrefix(header, "Bearer ")
	if !ok {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	if strings.HasPrefix(token, identity.AccessTokenPrefix) {
		if path != identity.MCPPath {
			return identity.Principal{}, identity.ErrUnauthenticated
		}
		return service.AuthenticateGrant(ctx, token, handle)
	}
	return service.AuthenticateKey(ctx, token)
}

// errSessionEnded is a session cookie that no longer signs anyone in.
var errSessionEnded = errors.New("identity: the session has ended")

// bySession returns the session's caller, no caller without a cookie, and
// errSessionEnded for a cookie of no session.
func bySession(ctx context.Context, service *identity.Service, r *http.Request, origin string) (identity.Principal, error) {
	if !safeMethod(r.Method) && r.Header.Get("Origin") != origin {
		return identity.Principal{}, ErrForeignOrigin
	}
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return identity.Principal{}, nil
	}
	p, err := service.Authenticate(ctx, cookie.Value)
	if errors.Is(err, identity.ErrUnauthenticated) {
		return identity.Principal{}, errSessionEnded
	}
	return p, err
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

// Status is the HTTP status of an identity error, and false for an error
// that is not the module's: the caller answers 500 for those.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		return http.StatusUnauthorized, true
	case errors.Is(err, identity.ErrForbidden), errors.Is(err, identity.ErrSignInAgain), errors.Is(err, ErrForeignOrigin),
		errors.Is(err, ErrKeyNotAllowed), errors.Is(err, ErrGuestNotAllowed):
		return http.StatusForbidden, true
	case errors.Is(err, identity.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, identity.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, identity.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, true
	case errors.Is(err, identity.ErrConflict), errors.Is(err, identity.ErrSignOnTaken):
		return http.StatusConflict, true
	case errors.Is(err, identity.ErrRateLimited):
		return http.StatusTooManyRequests, true
	case errors.Is(err, identity.ErrSignOnFailed):
		return http.StatusBadGateway, true
	case errors.Is(err, identity.ErrInviteInvalid), errors.Is(err, identity.ErrCeremonyFailed),
		errors.Is(err, identity.ErrLogoutInvalid), errors.Is(err, identity.ErrLogoutReplayed),
		errors.Is(err, ErrTokenInQuery):
		return http.StatusBadRequest, true
	}
	return 0, false
}

// Detail reports whether an identity error's text may go to the client: it
// names the field, the clashing state, the missing scope or the operation
// closed to guests. Other errors keep their cause to the server log, as a
// passkey verification error would tell an attacker which check failed.
func Detail(err error) bool {
	return errors.Is(err, identity.ErrInvalidInput) || errors.Is(err, identity.ErrConflict) ||
		errors.Is(err, identity.ErrTooLarge) || errors.Is(err, ErrKeyNotAllowed) || errors.Is(err, ErrGuestNotAllowed) ||
		errors.Is(err, identity.ErrSignInAgain)
}
