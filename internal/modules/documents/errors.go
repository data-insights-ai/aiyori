// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import "errors"

// The errors of the module; the HTTP adapter maps each to a status. Errors
// of the chat service (no access to a conversation, an archived one) pass
// through as they are.
var (
	// ErrNotFound: the document does not exist, or the caller may not read
	// its conversation (the two look the same from outside).
	ErrNotFound = errors.New("documents: not found")
	// ErrForbidden: the caller reads it but may not do this.
	ErrForbidden = errors.New("documents: not allowed")
	// ErrInvalidInput: a field is malformed or a commit breaks a rule.
	ErrInvalidInput = errors.New("documents: invalid input")
	// ErrConflict: the change clashes with the current state.
	ErrConflict = errors.New("documents: conflict")
	// ErrStale: the policy changed since the version the change names.
	ErrStale = errors.New("documents: the policy changed since")
	// ErrBehind: the commit was made too far back to move, or the commits
	// asked for are gone; the client catches up itself.
	ErrBehind = errors.New("documents: too far behind")
	// ErrOutdated: the client writes an older schema than the server.
	ErrOutdated = errors.New("documents: the client's schema is outdated")
	// ErrNewer: a later release wrote the document, or the client does.
	ErrNewer = errors.New("documents: written by a later release")
	// ErrUnsettled: members' devices hold different texts of a sealed
	// document; somebody chooses one first.
	ErrUnsettled = errors.New("documents: a text has to be chosen first")
	// ErrStaleEpoch: an entry was sealed in an epoch the conversation's
	// group left; the device seals it again (chat.ErrStaleEpoch).
	ErrStaleEpoch = errors.New("documents: sealed in an epoch the group left")
	// ErrTooMany: the person sent more commits than the policy allows.
	ErrTooMany = errors.New("documents: too many changes")
)
