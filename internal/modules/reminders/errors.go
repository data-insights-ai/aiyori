// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminders

import "errors"

// The errors of the module; the HTTP adapter maps each to a status. Errors
// of the chat service (no access to a message) pass through as they are.
var (
	// ErrNotFound: the reminder does not exist or is someone else's.
	ErrNotFound = errors.New("reminders: not found")
	// ErrForbidden: the caller may not do this, for example a key
	// without the scope to read.
	ErrForbidden = errors.New("reminders: not allowed")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("reminders: invalid input")
	// ErrConflict: too many reminders kept.
	ErrConflict = errors.New("reminders: conflict")
)
