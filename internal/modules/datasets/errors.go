// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import "errors"

// The errors of the module; the HTTP adapter maps each to a status. Errors
// of the chat service (no access to a channel, an archived one) pass
// through as they are.
var (
	// ErrNotFound: the data set does not exist, or the caller may not read
	// its channel (the two look the same from outside).
	ErrNotFound = errors.New("datasets: not found")
	// ErrForbidden: the caller reads the channel but may not do this.
	ErrForbidden = errors.New("datasets: not allowed")
	// ErrInvalidInput: a field is malformed or a cell does not fit.
	ErrInvalidInput = errors.New("datasets: invalid input")
	// ErrConflict: the change clashes with the current state.
	ErrConflict = errors.New("datasets: conflict")
	// ErrStale: the data set or the policy changed since the version named.
	ErrStale = errors.New("datasets: changed since")
	// ErrTooMany: more writes, or calls of a tool, than a minute allows.
	ErrTooMany = errors.New("datasets: too many")
	// ErrAgreement: the reader has not agreed to the source's tool with
	// its arguments, so it is not called.
	ErrAgreement = errors.New("datasets: the reader has not agreed to the tool")
	// ErrConnection: the reader has not connected the account the tool reads.
	ErrConnection = errors.New("datasets: the reader has not connected the account")
	// ErrDetached: the workflow's owner has not agreed to the readers.
	ErrDetached = errors.New("datasets: the workflow is detached")
	// ErrRejected: the workflow's first write was not accepted
	// (ReasonRejected).
	ErrRejected = errors.New("datasets: the first write was not accepted")
)

// errNoHolds is a removal without chat's answer on legal holds: it does
// nothing rather than lose what a hold may keep.
var errNoHolds = errors.New("datasets: no answer on legal holds (WithHolds)")
