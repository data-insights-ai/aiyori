// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// fork is a parallel step of branches, each a list of steps.
func fork(fields string, branches ...string) string {
	out := make([]string, len(branches))
	for i, b := range branches {
		out[i] = `{"steps":[` + b + `]}`
	}
	return `{"id":"fork","kind":"parallel"` + fields + `,"branches":[` + strings.Join(out, ",") + `]}`
}

// A branch reads the values before the parallel step and its own; the
// steps after the join read every branch's.
func TestAParallelStepJoinsItsBranchesValues(t *testing.T) {
	d := def(member,
		fork(`,"join":"any"`, `{"id":"x","kind":"post","text":"{{trigger.member}}"}`, `{"id":"y","kind":"post","text":"y"}`),
		`{"id":"after","kind":"post","text":"{{steps.x.message}} {{steps.y.message}} {{steps.fork.ended}}"}`)
	got := definition.Check([]byte(d))
	if len(got.Problems) != 0 {
		t.Fatalf("problems: %+v", got.Problems)
	}
	if len(got.Branches) != 1 || got.Branches[0].Path != "/steps/0/branches" || got.Branches[0].Count != 2 {
		t.Errorf("branches %+v", got.Branches)
	}
	if got.Steps != 4 {
		t.Errorf("steps %d", got.Steps)
	}
}

func TestAParallelStepsProblems(t *testing.T) {
	post := func(id, text string) string { return `{"id":"` + id + `","kind":"post","text":"` + text + `"}` }
	cases := map[string]struct {
		def  string
		path string
		code definition.Code
	}{
		"one branch": {def(member, fork(``, post("a", "a"))), "/steps/0/branches", definition.CodeList},
		"another branch's value": {def(member, fork(``, post("a", "a"), post("b", "{{steps.a.message}}"))),
			"/steps/0/branches/1/steps/0/text", definition.CodeUnknownReference},
		"n without join n":    {def(member, fork(`,"n":1`, post("a", "a"), post("b", "b"))), "/steps/0/n", definition.CodeJoinN},
		"join n without n":    {def(member, fork(`,"join":"n"`, post("a", "a"), post("b", "b"))), "/steps/0/n", definition.CodeJoinN},
		"n past the branches": {def(member, fork(`,"join":"n","n":3`, post("a", "a"), post("b", "b"))), "/steps/0/n", definition.CodeJoinN},
		"an empty branch":     {def(member, fork(``, post("a", "a"), ``)), "/steps/0/branches/1/steps", definition.CodeSteps},
		"a field of a branch": {def(member, `{"id":"fork","kind":"parallel","branches":[{"steps":[`+post("a", "a")+`]},{"name":"x","steps":[`+post("b", "b")+`]}]}`),
			"/steps/0/branches/1/name", definition.CodeUnknownField},
		"a branch no object": {def(member, `{"id":"fork","kind":"parallel","branches":[{"steps":[`+post("a", "a")+`]},[]]}`),
			"/steps/0/branches/1", definition.CodeBranch},
	}
	for name, c := range cases {
		got := definition.Check([]byte(c.def))
		if !slices.ContainsFunc(got.Problems, func(p definition.Problem) bool { return p.Path == c.path && p.Code == c.code }) {
			t.Errorf("%s: %+v, want %s at %s", name, got.Problems, c.code, c.path)
		}
	}
}
