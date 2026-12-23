// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"errors"
	"fmt"
)

// The errors the service returns; the HTTP adapter maps each to a status.
// Errors of chat and identity pass through unchanged.
var (
	// ErrNotFound: the integration does not exist, or the caller may not
	// see it.
	ErrNotFound = errors.New("integrations: not found")
	// ErrForbidden: the caller sees it but may not do this.
	ErrForbidden = errors.New("integrations: not allowed")
	// ErrInvalidInput: a field is malformed; the text names the field.
	ErrInvalidInput = errors.New("integrations: invalid input")
	// ErrConflict: the change clashes with the current state, such as a
	// command name that is taken.
	ErrConflict = errors.New("integrations: conflict")
	// ErrBadToken: an incoming webhook's token is wrong, or the webhook
	// does not exist (the two look the same).
	ErrBadToken = errors.New("integrations: wrong webhook token")
	// ErrRateLimited: an incoming webhook posted more than its limit.
	ErrRateLimited = errors.New("integrations: too many messages")
	// ErrKeyReused: an incoming webhook's request had an Idempotency-Key
	// that another body used.
	ErrKeyReused = fmt.Errorf("%w: the Idempotency-Key was used with another body", ErrInvalidInput)
	// ErrUnavailable: an outside service did not answer as it should.
	ErrUnavailable = errors.New("integrations: the outside service did not answer")
)

// ErrNotifyAllRefused: an integration a channel owner created mentioned
// the whole channel; only those an admin created may. The message is
// refused, not posted without the mention, as chat does.
var ErrNotifyAllRefused = fmt.Errorf("%w: @channel and @here: only integrations an admin created may notify a whole channel", ErrForbidden)

// ErrCopied: the upgrade to 0.5.0 copied the webhook or command into a
// workflow, whose row it is now (ADR 0037); it is changed as its workflow.
var ErrCopied = fmt.Errorf("%w: the upgrade made this a workflow; change the workflow", ErrConflict)
