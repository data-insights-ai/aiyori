// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runtime

import (
	"time"
	"uuid"
)

// EnvelopeVersion is the version of the invocation envelope Aiyori sends
// (InvocationEnvelope): an owner opts in to it, and an older opt-in sends
// none, so a receiver never gets a version it did not agree to.
const EnvelopeVersion = 1

// Envelope is an owner's opt-in to the invocation envelope of a version
// for their agent: with it and a webhook a service account is external
// (Account.OptedIn).
type Envelope struct {
	AgentID   uuid.UUID
	Version   int
	OptedInBy uuid.UUID
	OptedInAt time.Time
}
