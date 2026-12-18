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
// applied. Its text names the part and whether the parts created before
// it were undone, never the operation's own text, which may hold values;
// its status and problem type are the operation's (Unwrap).
type PartError struct {
	Index int
	Kind  string
	// Created says the parts before it had been created: they were undone
	// in reverse, but for UndoFailed, the indexes whose undoing failed.
	Created    bool
	UndoFailed []int
	Err        error
}

func (e *PartError) Error() string {
	switch {
	case !e.Created:
		return fmt.Sprintf("templates: the %s part (parts/%d) is refused; nothing was created", e.Kind, e.Index)
	case len(e.UndoFailed) > 0:
		return fmt.Sprintf("templates: the %s part (parts/%d) failed; the parts created before it were undone but for parts %v", e.Kind, e.Index, e.UndoFailed)
	}
	return fmt.Sprintf("templates: the %s part (parts/%d) failed; the parts created before it were undone", e.Kind, e.Index)
}

func (e *PartError) Unwrap() error { return e.Err }
