// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package audit

import "context"

// Request is where an action came from: the request id and the client's
// address. The api puts it into every request's context (WithRequest).
type Request struct {
	ID string
	IP string
}

type requestKey struct{}

// WithRequest returns ctx carrying r for the entries recorded in it.
func WithRequest(ctx context.Context, r Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

// RequestFrom is where the action of ctx came from; zero outside a request.
func RequestFrom(ctx context.Context) Request {
	r, _ := ctx.Value(requestKey{}).(Request)
	return r
}
