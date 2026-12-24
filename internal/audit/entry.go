// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package audit

import (
	"context"
	"time"
	"uuid"
)

// Outcome is how the action ended.
type Outcome string

// The outcomes; the zero Outcome records as OutcomeSuccess.
const (
	OutcomeSuccess Outcome = "success"
	OutcomeFailure Outcome = "failure"
	OutcomeDenied  Outcome = "denied"
)

// Entry is what a module records. It names identifiers, never content or
// secrets (A.8.12): Details holds ids, names of fields, roles and scopes.
type Entry struct {
	Action Action
	// Target is what it was done to, as a path: "channels/<id>".
	Target string
	// Actor is the account that acted; zero when it is unknown (a failed
	// sign-in) or the operator (Details "by").
	Actor uuid.UUID
	// KeyID is the API key the actor used; zero for a browser session.
	KeyID   uuid.UUID
	Outcome Outcome
	Details map[string]string
}

// Event is a recorded entry as admins read it.
type Event struct {
	ID        string
	At        time.Time
	Actor     uuid.UUID
	KeyID     uuid.UUID
	Action    Action
	Target    string
	Outcome   Outcome
	IP        string
	RequestID string
	Details   map[string]string
}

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

// Filter narrows a listing; zero fields match everything. Since and
// Until are both included.
type Filter struct {
	Actor uuid.UUID
	// About keeps the entries that name the account anywhere: as actor,
	// in the target or in the details.
	About        uuid.UUID
	Action       Action
	Since, Until time.Time
}

// Page is one page of events, newest first, and the cursor of the next,
// empty after the last.
type Page struct {
	Items []Event
	Next  string
}
