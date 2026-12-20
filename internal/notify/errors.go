// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import "errors"

// The errors the service returns; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: the notification or conversation does not exist, or
	// the caller may not see it.
	ErrNotFound = errors.New("notify: not found")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("notify: invalid input")
	// ErrConflict: the proposal is not decided here (a workflow's question
	// is answered at its message, its calls confirmed in a browser session).
	ErrConflict = errors.New("notify: conflict")
)
