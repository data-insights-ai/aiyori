// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import "errors"

// ModuleName is the module's name: its schema and fragment.
const ModuleName = "shares"

// EventChanged is the realtime event on a channel whose share was
// created, connected or ended, or one of whose deliveries to the other
// side finished; its readers refetch its share.
const EventChanged = "share.changed"

// The errors the service returns; the HTTP adapter maps each to a status.
// Errors of chat and identity pass through unchanged.
var (
	// ErrNotFound: the share does not exist, or the caller may not see it.
	ErrNotFound = errors.New("shares: not found")
	// ErrForbidden: the caller sees it but may not do this.
	ErrForbidden = errors.New("shares: not allowed")
	// ErrInvalidInput: a field is malformed; the text names the field.
	ErrInvalidInput = errors.New("shares: invalid input")
	// ErrConflict: the change clashes with the current state, such as a
	// channel shared already.
	ErrConflict = errors.New("shares: conflict")
	// ErrBadToken: a code or an event's signature is wrong, or the share
	// does not exist (the two look the same).
	ErrBadToken = errors.New("shares: wrong code or signature")
	// ErrRateLimited: the other side sent more events than its limit.
	ErrRateLimited = errors.New("shares: too many events")
	// ErrUnavailable: the other side did not answer as it should.
	ErrUnavailable = errors.New("shares: the other side did not answer")
)
