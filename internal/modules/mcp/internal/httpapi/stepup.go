// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"slices"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A connected tool signed in with OAuth (docs/explanation/mcp-oauth.md) that calls an
// operation beyond its grant is answered 403 insufficient_scope with the
// scopes it would need, so its client can ask the person for more
// (MCP authorization, step-up); an API key gets the refusal as the tool
// result, as before, since nobody can widen a key from the client. A task
// tool runs none of its operations when the grant lacks the scope of one
// it may call (preflight), so a write it made is not repeated when the
// client calls it again after the person's consent.

type stepUpKey struct{}

// stepUp collects the scopes a grant's call lacked, of the operations
// ops declares for each task tool.
type stepUp struct {
	ops    *Ops
	mu     sync.Mutex
	scopes []string
}

// lacks notes that the call needed scope, which the grant lacks.
func lacks(ctx context.Context, scope string) {
	if s, ok := ctx.Value(stepUpKey{}).(*stepUp); ok {
		s.mu.Lock()
		s.scopes = append(s.scopes, scope)
		s.mu.Unlock()
	}
}

// lacksScope tells whether a grant's caller lacks every one of scopes,
// which an operation needs one of; the first is noted, the one a step-up
// asks for.
func lacksScope(ctx context.Context, scopes ...string) bool {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.ViaGrant() || slices.ContainsFunc(scopes, p.Allows) {
		return false
	}
	lacks(ctx, scopes[0])
	return true
}

// withStepUp serves a grant's request into a buffer: should a call lack a
// scope, the answer is the 403 instead of the tool result. Other callers
// pass through.
func withStepUp(next http.Handler, o *Ops) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := identity.PrincipalFrom(r.Context())
		if err != nil || !p.ViaGrant() {
			next.ServeHTTP(w, r)
			return
		}
		s := &stepUp{ops: o}
		buf := &buffered{header: http.Header{}}
		next.ServeHTTP(buf, r.WithContext(context.WithValue(r.Context(), stepUpKey{}, s)))
		if len(s.scopes) > 0 {
			insufficientScope(w, o, p, slices.Compact(slices.Sorted(slices.Values(s.scopes))))
			return
		}
		maps.Copy(w.Header(), buf.header)
		w.WriteHeader(buf.code())
		_, _ = w.Write(buf.body.Bytes()) // the client went away; nothing to report
	})
}

// buffered is a response held until the call is over.
type buffered struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *buffered) Header() http.Header         { return b.header }
func (b *buffered) Write(p []byte) (int, error) { return b.body.Write(p) }
func (b *buffered) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *buffered) code() int {
	if b.status == 0 {
		return http.StatusOK
	}
	return b.status
}

// preflight notes every scope the operations tool may call (Offer.Needs
// and May) need that a grant's caller lacks, and reports whether it
// lacks any: the tool then runs none of them, and withStepUp answers the
// 403. It runs on the parsed tool call, whatever its size.
func preflight(ctx context.Context, tool string) bool {
	s, ok := ctx.Value(stepUpKey{}).(*stepUp)
	if !ok {
		return false
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return false
	}
	lacked := false
	for _, name := range s.ops.needs[tool] {
		if scopes := s.ops.byName[name].Scopes; !slices.ContainsFunc(scopes, p.Allows) {
			lacks(ctx, scopes[0])
			lacked = true
		}
	}
	return lacked
}

// insufficientScope is the 403 that names every scope the grant of p
// would need with lacked (RFC 6750 section 3.1), as o's challenge words it.
func insufficientScope(w http.ResponseWriter, o *Ops, p identity.Principal, lacked []string) {
	want := slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(p.Scopes), lacked...))))
	w.Header().Set("WWW-Authenticate", o.challenge(want))
	http.Error(w, "the connection lacks a scope; sign in again to grant it", http.StatusForbidden)
}
