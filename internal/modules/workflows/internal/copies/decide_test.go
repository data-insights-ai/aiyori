// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// The one rule over every state of a copy and of its source: a source is
// active while its copy runs as copied, paused while the copy is
// disabled, held or changed, deleted once the copy is; a held copy goes
// with its source, but a person's.
func TestTheSourceIsWhatItsCopyIs(t *testing.T) {
	const (
		gone     = module.CopySourceGone
		uncopied = module.CopySourceUncopied
		active   = module.CopySourceActive
		paused   = module.CopySourcePaused
	)
	want := map[copyState]map[module.CopySource][2]step{ // [channel's, person's]
		copyNone: {gone: {stepNone, stepNone}, uncopied: {stepNone, stepNone}, active: {stepDelete, stepDelete}, paused: {stepDelete, stepDelete}},
		copyDeleted: {
			gone: {stepDelete, stepDelete}, uncopied: {stepDelete, stepDelete}, active: {stepDelete, stepDelete}, paused: {stepDelete, stepDelete},
		},
		copyHeld: {gone: {stepDrop, stepNone}, uncopied: {stepPause, stepPause}, active: {stepPause, stepPause}, paused: {stepNone, stepNone}},
		copyOn:   {gone: {stepNone, stepNone}, uncopied: {stepActivate, stepActivate}, active: {stepNone, stepNone}, paused: {stepActivate, stepActivate}},
		copyOff:  {gone: {stepNone, stepNone}, uncopied: {stepPause, stepPause}, active: {stepPause, stepPause}, paused: {stepNone, stepNone}},
	}
	for c, sources := range want {
		sources[module.CopySourcePrivileged] = sources[active] // privileged is active to the rule
		for src, steps := range sources {
			for i, personal := range []bool{false, true} {
				got := decide(c, src, personal)
				if got != steps[i] {
					t.Errorf("copy %d, source %q, personal %v: step %d; want %d", c, src, personal, got, steps[i])
				}
			}
		}
	}
}

// A copy's state: one a version was written to runs changed, whatever
// its pause; one paused as the copy left it is held.
func TestACopysState(t *testing.T) {
	on := workflows.Workflow{Enabled: true, CopyLimits: true}
	for _, c := range []struct {
		st   workflows.CopyState
		want copyState
	}{
		{workflows.CopyState{}, copyNone},
		{workflows.CopyState{Deleted: true}, copyDeleted},
		{workflows.CopyState{Found: true, Workflow: on}, copyOn},
		{workflows.CopyState{Found: true, Workflow: workflows.Workflow{Enabled: true}}, copyOff},
		{workflows.CopyState{Found: true, Workflow: workflows.Workflow{CopyLimits: true}}, copyOff},
		{workflows.CopyState{Found: true, Workflow: workflows.Workflow{CopyLimits: true, PausedReason: workflows.ErrorSourcePaused}}, copyHeld},
		{workflows.CopyState{Found: true, Workflow: workflows.Workflow{CopyLimits: true, PausedReason: workflows.ErrorReview}}, copyHeld},
		{workflows.CopyState{Found: true, Workflow: workflows.Workflow{PausedReason: workflows.ErrorOwnerLost}}, copyOff},
	} {
		if got := stateOf(c.st); got != c.want {
			t.Errorf("%+v: %d; want %d", c.st, got, c.want)
		}
	}
}
