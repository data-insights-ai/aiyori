// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

import (
	"errors"
	"fmt"
)

// The errors of the module; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: no template or applied template has the id, or not one
	// the caller sees.
	ErrNotFound = errors.New("templates: not found")
	// ErrInvalidInput: a field of the request is malformed.
	ErrInvalidInput = errors.New("templates: invalid input")
	// ErrStale: the template or a skill changed since the preview.
	ErrStale = errors.New("templates: changed since the preview; preview again")
)

// Invalid is a request whose values have problems, each at its path.
type Invalid struct{ Problems []Problem }

func (e *Invalid) Error() string {
	if len(e.Problems) == 0 {
		return ErrInvalidInput.Error()
	}
	p := e.Problems[0]
	return ErrInvalidInput.Error() + ": " + p.Path + ": " + p.Message
}

// Is makes errors.Is(err, ErrInvalidInput) hold.
func (e *Invalid) Is(target error) bool { return target == ErrInvalidInput }

// PartError is a part's operation refusing or failing while a template is
// applied, updated or removed. Its text names the part and what became of the
// others, never the operation's own text, which may hold values; its
// status and problem type are the operation's (Unwrap).
type PartError struct {
	Index int
	Kind  string
	// Removing is a failure while the applied template was removed: the
	// parts removed before it stay removed, and the applied template stays.
	Removing bool
	// Updating is a refusal or a failure while the applied template was
	// updated; with Removing, of a part the new version does not have.
	Updating bool
	// Created says the parts before it had been created: they were undone
	// in reverse, but for UndoFailed, the indexes whose undoing failed.
	Created    bool
	UndoFailed []int
	Err        error
}

func (e *PartError) Error() string {
	switch {
	case e.Updating:
		return e.updating()
	case e.Removing:
		return fmt.Sprintf("templates: removing the %s part (parts/%d) failed; "+
			"the parts removed before it stay removed, and removing again goes on from it", e.Kind, e.Index)
	case !e.Created:
		return fmt.Sprintf("templates: the %s part (parts/%d) is refused; nothing was created", e.Kind, e.Index)
	case len(e.UndoFailed) > 0:
		return fmt.Sprintf("templates: the %s part (parts/%d) failed; the parts created before it were undone but for parts %v", e.Kind, e.Index, e.UndoFailed)
	}
	return fmt.Sprintf("templates: the %s part (parts/%d) failed; the parts created before it were undone", e.Kind, e.Index)
}

func (e *PartError) updating() string {
	switch {
	case e.Removing:
		return fmt.Sprintf("templates: the applied template was updated, but removing the %s part (parts/%d) its new version does not have failed; "+
			"updating again goes on from it", e.Kind, e.Index)
	case !e.Created:
		return fmt.Sprintf("templates: the update of the %s part (parts/%d) is refused; nothing was changed", e.Kind, e.Index)
	case len(e.UndoFailed) > 0:
		return fmt.Sprintf("templates: updating the %s part (parts/%d) failed; the changes before it were undone but for parts %v", e.Kind, e.Index, e.UndoFailed)
	}
	return fmt.Sprintf("templates: updating the %s part (parts/%d) failed; the changes before it were undone", e.Kind, e.Index)
}

func (e *PartError) Unwrap() error { return e.Err }
