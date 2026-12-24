// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"errors"
	"fmt"
)

// The errors of the module; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: the workflow does not exist, or the caller may not read
	// its channel (the two look the same from outside).
	ErrNotFound = errors.New("workflows: not found")
	// ErrForbidden: the caller reads the channel but may not manage its
	// workflows.
	ErrForbidden = errors.New("workflows: not allowed")
	// ErrInvalidInput: a field is malformed; Invalid carries every problem
	// of a definition.
	ErrInvalidInput = errors.New("workflows: invalid input")
	// ErrConflict: the name is taken in the channel, the channel holds its
	// limit of workflows, the workflow is no longer at the version read, or
	// it is enabled while an admin has disabled its account.
	ErrConflict = errors.New("workflows: conflict")
	// ErrNameTaken is ErrConflict for a name another workflow of the
	// channel has: the client asks for another name and keeps the rest.
	ErrNameTaken = fmt.Errorf("%w: name: the channel has a workflow of this name", ErrConflict)
	// ErrBuiltInTaken is ErrConflict for a built-in workflow the channel has
	// already: what ships it changes that one.
	ErrBuiltInTaken = fmt.Errorf("%w: the channel has this built-in workflow", ErrConflict)
	// ErrStale is ErrConflict for a change from a version no longer
	// stored: a workflow (its version, state, owner or name), the
	// workspace's policy or a channel's limits changed meanwhile; the
	// client reads it again.
	ErrStale = fmt.Errorf("%w: version: it changed meanwhile; read it again", ErrConflict)
	// ErrUnseen is ErrConflict for a confirmation that names no version
	// where the person may have seen another one's calls: the client reads
	// the workflow again and names the version it shows.
	ErrUnseen = fmt.Errorf("%w: version: read the workflow again and confirm the version you saw", ErrConflict)
	// ErrDataExpired is ErrConflict for a failed run whose data its
	// channel's retention emptied: retried, its steps would read nothing.
	ErrDataExpired = fmt.Errorf("%w: the run's data went with its channel's retention; start a new run", ErrConflict)
)

// Invalid is ErrInvalidInput with the problems of a definition, each at
// its path in the request.
type Invalid struct{ Problems []Problem }

func (e *Invalid) Error() string {
	if len(e.Problems) == 0 {
		return ErrInvalidInput.Error()
	}
	p := e.Problems[0]
	msg := ErrInvalidInput.Error() + ": " + p.Path + ": " + p.Message
	if n := len(e.Problems) - 1; n > 0 {
		msg += " (and more; validateWorkflow lists them all)"
	}
	return msg
}

// Is makes errors.Is(err, ErrInvalidInput) hold.
func (e *Invalid) Is(target error) bool { return target == ErrInvalidInput }

// ErrNoHolds refuses a removal when the holds cannot be read: what a
// hold keeps must never go.
var ErrNoHolds = errors.New("workflows: the legal holds are not wired; nothing is removed")
