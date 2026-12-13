// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drafts

import "errors"

// The errors of the module; the HTTP adapter maps each to a status. Errors
// of the chat service (no access to a channel, an end-to-end encrypted one) pass through as they are.
var (
	// ErrNotFound: the draft does not exist or is someone else's.
	ErrNotFound = errors.New("drafts: not found")
	// ErrForbidden: the caller may not do this, for example a key
	// without the scope to post.
	ErrForbidden = errors.New("drafts: not allowed")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("drafts: invalid input")
	// ErrConflict: too many drafts kept.
	ErrConflict = errors.New("drafts: conflict")
)
