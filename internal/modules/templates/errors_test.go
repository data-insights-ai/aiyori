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
		"were undone but for parts [1]":         {Created: true, UndoFailed: []int{1}},
		"the applied template was updated, but": {Removing: true},
	} {
		e.Index, e.Kind, e.Updating, e.Err = 3, "workflow", true, cause
		got := e.Error()
		if !strings.Contains(got, want) || !strings.Contains(got, "workflow part (parts/3)") || strings.Contains(got, "secret") || !errors.Is(&e, cause) {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
