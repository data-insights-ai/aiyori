// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// The channel's owners switch a built-in workflow off and on and delete
// it; what it is changes only by what ships it.
func TestABuiltInWorkflowIsOnlySwitchedOnAndOff(t *testing.T) {
	w := newWorld(t)
	r := w.request(w.welcome())
	r.BuiltIn = workflows.BuiltInUpkeep
	created, err := w.s.Create(w.as(w.owner), r)
	if err != nil || created.BuiltIn != workflows.BuiltInUpkeep {
		t.Fatalf("%+v %v", created, err)
	}
	for name, ch := range map[string]workflows.Change{
		"name":       {Version: 1, Name: new("Mine")},
		"definition": {Version: 1, Definition: []byte(w.welcome())},
		"autonomy":   {Version: 1, Autonomy: new(identity.AutonomyAct)},
	} {
		if _, err := w.s.Update(w.as(w.owner), created.ID, ch); !errors.Is(err, workflows.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Who does not manage it reads that, not how it changes.
	if _, err := w.s.Update(w.as(w.member), created.ID, workflows.Change{Version: 1, Name: new("Mine")}); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	off, err := w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: 1, Enabled: new(false)})
	if err != nil || off.Enabled {
		t.Fatalf("off: %+v %v", off, err)
	}
	next, err := w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: 1, Enabled: new(true), Definition: []byte(w.welcome()), BuiltIn: true})
	if err != nil || next.Version != 2 || !next.Enabled {
		t.Errorf("by what ships it: %+v %v", next, err)
	}
	if err := w.s.Delete(w.as(w.owner), created.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

// An encrypted channel takes no workflow of its own, so no upkeep either.
func TestAnEncryptedChannelTakesNoUpkeep(t *testing.T) {
	w := newWorld(t)
	r := w.request(w.welcome())
	r.ChannelID, r.BuiltIn = w.sealed, workflows.BuiltInUpkeep
	_, err := w.s.Create(w.as(w.owner), r)
	if !errors.Is(err, workflows.ErrInvalidInput) || !strings.Contains(err.Error(), "end-to-end encrypted") {
		t.Errorf("got %v", err)
	}
}
