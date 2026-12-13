// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import "errors"

// The errors of the module; the HTTP adapter maps each to a status. Errors
// of the chat service (no access to a channel, an archived channel) pass
// through as they are.
var (
	// ErrNotFound: the item does not exist or is someone else's.
	ErrNotFound = errors.New("scheduledmessages: not found")
	// ErrForbidden: the caller may not do this, for example a key
	// without the scope to post.
	ErrForbidden = errors.New("scheduledmessages: not allowed")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("scheduledmessages: invalid input")
	// ErrConflict: the change clashes with the current state, for example
	// a message that is being sent or too many kept items.
	ErrConflict = errors.New("scheduledmessages: conflict")
)
