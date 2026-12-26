// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
)

// A part's error while updating says what became of the update and names
// the part, never its operation's text.
func TestAnUpdatesErrorSaysWhatIsLeft(t *testing.T) {
	cause := errors.New("secret")
	for want, e := range map[string]templates.PartError{
		"is refused; nothing was changed":       {},
		"the changes before it were undone":     {Created: true},
		"were undone but for parts [1]":         {Created: true, Leftovers: templates.Leftovers{UndoFailed: []int{1}}},
		"parts [2] belonged to someone else":    {Created: true, Leftovers: templates.Leftovers{TurnedOff: []int{2}}},
		"the applied template was updated, but": {Removing: true},
	} {
		e.Index, e.Kind, e.Updating, e.Err = 3, "workflow", true, cause
		got := e.Error()
		if !strings.Contains(got, want) || !strings.Contains(got, "workflow part (parts/3)") || strings.Contains(got, "secret") || !errors.Is(&e, cause) {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A removal refused before it began says that nothing was removed.
func TestARefusedRemovalSaysNothingWasRemoved(t *testing.T) {
	e := templates.PartError{Index: 3, Kind: "workflow", Removing: true, Refused: true, Err: errors.New("secret")}
	if got := e.Error(); !strings.Contains(got, "nothing was removed") || strings.Contains(got, "secret") {
		t.Errorf("%q", got)
	}
}

// What is left once storing failed is told without the store's own text,
// and nothing left is the error alone.
func TestAnUndoneRequestSaysWhatIsLeft(t *testing.T) {
	cause := errors.New("secret")
	if err := templates.Undone(cause, templates.Leftovers{}); err != cause { //nolint:errorlint // the very error
		t.Errorf("nothing left: %v", err)
	}
	err := templates.Undone(cause, templates.Leftovers{UndoFailed: []int{1}, TurnedOff: []int{3}})
	if !errors.Is(err, cause) || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "but for parts [1]; the workflows of parts [3]") {
		t.Errorf("left: %v", err)
	}
	err = templates.Undone(templates.ErrStale, templates.Leftovers{TurnedOff: []int{3}})
	if !strings.Contains(err.Error(), "preview again") {
		t.Errorf("stale: %v", err)
	}
}
