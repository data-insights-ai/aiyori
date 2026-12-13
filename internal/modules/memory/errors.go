// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import "errors"

// The errors of the module; the HTTP adapter maps each to a status. Errors
// of the chat service (no access to a channel, an archived channel) and
// of the reminders module (a reminder refused) pass through as they are.
var (
	// ErrNotFound: the entry or note does not exist, or the caller may not
	// see it (the two look the same from outside).
	ErrNotFound = errors.New("memory: not found")
	// ErrForbidden: the caller sees it but may not do this, for example an
	// assistant confirming an entry.
	ErrForbidden = errors.New("memory: not allowed")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("memory: invalid input")
	// ErrConflict: the change clashes with the current state, for example
	// confirming an entry twice or too many kept items.
	ErrConflict = errors.New("memory: conflict")
)
