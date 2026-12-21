// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

const parallel = `{"trigger":{"kind":"member"},"steps":[
  {"id":"p","kind":"parallel","join":"n","n":2,"branches":[
    {"steps":[{"id":"a","kind":"wait","minutes":1},{"id":"b","kind":"wait","minutes":1}]},
    {"steps":[{"id":"c","kind":"condition","comparisons":[{"value":"{{trigger.member}}","op":"empty"}],
      "then":[{"id":"d","kind":"wait","minutes":1}]}]},
    {"steps":[{"id":"e","kind":"wait","minutes":1}]}
  ]},
  {"id":"f","kind":"wait","minutes":1}
]}`

// A branch goes through its own steps and ends with its last, where the
// parallel step joins; the run goes on after the parallel step.
func TestABranchEndsWhereTheParallelStepJoins(t *testing.T) {
	p, err := engine.Parse([]byte(parallel))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/steps/0/branches/0/steps/0": "/steps/0/branches/0/steps/1", "/steps/0/branches/0/steps/1": "",
		"/steps/0/branches/1/steps/0/then/0": "", "/steps/0": "/steps/1",
	} {
		if got := p.Next(path); got != want {
			t.Errorf("after %s: %q, want %q", path, got, want)
		}
	}
	branches := p.Branches("/steps/0")
	if !slices.Equal(branches, []string{"/steps/0/branches/0", "/steps/0/branches/1", "/steps/0/branches/2"}) {
		t.Errorf("branches %v", branches)
	}
	if got := p.FirstOf(branches[2]); got != "/steps/0/branches/2/steps/0" {
		t.Errorf("first %q", got)
	}
	st, err := p.Step("/steps/0/branches/1/steps/0/then/0")
	if err != nil || st.ID != "d" {
		t.Errorf("step %+v %v", st, err)
	}
	for _, bad := range []string{"/steps/0/branches/0", "/steps/0/then/0/steps/0", "/steps/0/branches/0/then/0"} {
		if _, err := p.Step(bad); err == nil {
			t.Errorf("%s is no step", bad)
		}
	}
	if got := engine.BranchOf("/steps/0/branches/1/steps/0/then/0"); got != "/steps/0/branches/1" {
		t.Errorf("branch of %q", got)
	}
	if kinds := p.StepKinds(); len(kinds) != 7 || kinds["d"] != "wait" {
		t.Errorf("kinds %v", kinds)
	}
}

func TestAParallelStepJoinsOnAllAnyOrN(t *testing.T) {
	cases := []struct {
		fields       map[string]any
		ended, total int
		want         bool
	}{
		{map[string]any{}, 2, 3, false},
		{map[string]any{"join": "all"}, 3, 3, true},
		{map[string]any{"join": "any"}, 1, 3, true},
		{map[string]any{"join": "any"}, 0, 3, false},
		{map[string]any{"join": "n", "n": 2.0}, 1, 3, false},
		{map[string]any{"join": "n", "n": 2.0}, 2, 3, true},
	}
	for _, c := range cases {
		if got := engine.Joined(c.fields, c.ended, c.total); got != c.want {
			t.Errorf("%v with %d of %d: %v", c.fields, c.ended, c.total, got)
		}
	}
}
