// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package audit

import (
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
