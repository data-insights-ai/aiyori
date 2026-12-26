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
	// ErrForbidden: the caller, or the policy, does not allow it.
	ErrForbidden = errors.New("templates: forbidden")
	// ErrVersion: the written template or the policy is no longer at the
	// version the change names.
	ErrVersion = errors.New("templates: changed since it was read")
	// ErrLimit: the author or the workspace has as many written templates
	// as the policy allows.
	ErrLimit = errors.New("templates: at the policy's limit of written templates")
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
	// Refused is, with Removing, one before anything was removed.
	Refused bool
	// Updating is a refusal or a failure while the applied template was
	// updated; with Removing, of a part the new version does not have.
	Updating bool
	// Created says the parts before it had been created: they were undone
	// in reverse, but for the Leftovers.
	Created bool
	Leftovers
	Err error
}

// Leftovers are the parts, by index, that undoing did not leave as they
// were: UndoFailed as the failed request wrote them or as somebody
// changed them since, and workflows another person owned, whose owner is
// the caller now: TurnedOff run again once someone enables them, TakenOver
// were not enabled before.
type Leftovers struct{ UndoFailed, TurnedOff, TakenOver []int }

func (l Leftovers) String() string {
	out := ""
	if len(l.UndoFailed) > 0 {
		out = fmt.Sprintf(" but for parts %v", l.UndoFailed)
	}
	if len(l.TurnedOff) > 0 {
		out += fmt.Sprintf("; the workflows of parts %v belonged to someone else, are yours now and are turned off until someone enables them", l.TurnedOff)
	}
	if len(l.TakenOver) > 0 {
		out += fmt.Sprintf("; the workflows of parts %v, which are not enabled, belonged to someone else and are yours now", l.TakenOver)
	}
	return out
}

// UndoneError is a request that failed, with Err, once all its parts were
// written, and whose undoing left something. Its text is no text of Err's.
type UndoneError struct {
	Leftovers
	Err error
}

// Undone is err, as an UndoneError when undoing left something.
func Undone(err error, left Leftovers) error {
	if left.String() == "" {
		return err
	}
	return &UndoneError{Leftovers: left, Err: err}
}

func (e *UndoneError) Error() string {
	why := "templates: storing the result failed"
	if errors.Is(e.Err, ErrStale) {
		why = ErrStale.Error()
	}
	return why + "; the changes were undone" + e.String()
}

func (e *UndoneError) Unwrap() error { return e.Err }

func (e *PartError) Error() string {
	switch {
	case e.Updating:
		return e.updating()
	case e.Removing && e.Refused:
		return fmt.Sprintf("templates: removing the %s part (parts/%d) is refused; nothing was removed", e.Kind, e.Index)
	case e.Removing:
		return fmt.Sprintf("templates: removing the %s part (parts/%d) failed; "+
			"the parts removed before it stay removed, and removing again goes on from it", e.Kind, e.Index)
	case !e.Created:
		return fmt.Sprintf("templates: the %s part (parts/%d) is refused; nothing was created", e.Kind, e.Index)
	}
	return fmt.Sprintf("templates: the %s part (parts/%d) failed; the parts created before it were undone%s", e.Kind, e.Index, e.Leftovers)
}

func (e *PartError) updating() string {
	switch {
	case e.Removing:
		return fmt.Sprintf("templates: the applied template was updated, but removing the %s part (parts/%d) its new version does not have failed; "+
			"updating again goes on from it", e.Kind, e.Index)
	case !e.Created:
		return fmt.Sprintf("templates: the update of the %s part (parts/%d) is refused; nothing was changed", e.Kind, e.Index)
	}
	return fmt.Sprintf("templates: updating the %s part (parts/%d) failed; the changes before it were undone%s", e.Kind, e.Index, e.Leftovers)
}

func (e *PartError) Unwrap() error { return e.Err }
