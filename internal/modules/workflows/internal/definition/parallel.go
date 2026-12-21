// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import "maps"

// MaxBranches bounds a parallel step's branches whatever the operator
// configures: each open branch is acted on in every job of its run.
const MaxBranches = 20

// parallelKind runs its branches side by side and joins them (docs/explanation/workflows.md,
// "Steps"). A branch is {"steps": [...]}; it reads the values of the
// steps before the parallel step and its own, and the steps after the
// join read every branch's (a branch the join canceled gave none).
var parallelKind = Kind{Name: "parallel", Fields: []Field{
	{Name: "branches", Type: FieldBranches, Required: true, Min: 2, Max: MaxBranches,
		Doc: "the branches, each {\"steps\": [...]}, run side by side; at most the policy's branches per parallel step"},
	{Name: "join", Type: FieldChoice, Values: []string{"all", "any", "n"},
		Doc: "go on once all branches ended (the default), any one, or n of them; the join cancels the branches still open and closes their forms"},
	{Name: "n", Type: FieldNumber, Min: 1, Max: MaxBranches, Doc: "with join n, how many branches end before the run goes on"},
}, Results: map[string]ValueType{"ended": ValueText, "endedCount": ValueNumber}, check: checkParallel}

// Branches is a parallel step's branches and their field, for the
// policy's branches per parallel step.
type Branches struct {
	Path  string
	Count int
}

// branches checks a parallel step's branches, each a list of steps in
// the scope around the step, and keeps what they give for the steps
// after the join (joined).
func (c *checker) branches(path string, f Field, v any, sc scope) {
	items, ok := v.([]any)
	if !ok || len(items) < listMin(f) || len(items) > f.Max {
		c.add(path, CodeList, Params{"min": listMin(f), "max": f.Max})
		return
	}
	c.out.Branches = append(c.out.Branches, Branches{Path: path, Count: len(items)})
	given := map[string]ValueType{}
	for i, item := range items {
		at := itemPath(path, i)
		branch, ok := item.(map[string]any)
		if !ok {
			c.add(at, CodeBranch, nil)
			continue
		}
		for name := range branch {
			if name != "steps" {
				c.add(at+"/"+name, CodeUnknownField, Params{"of": "a branch"})
			}
		}
		maps.Copy(given, c.steps(at+"/steps", branch["steps"], sc))
	}
	if c.joined == nil {
		c.joined = map[string]map[string]ValueType{}
	}
	c.joined[path] = given
}

// checkParallel allows n with join n alone, and no more than the
// branches there are.
func checkParallel(n node, c *checker) {
	count, has := n.fields["n"].(float64)
	switch {
	case (n.fields["join"] == "n") != has:
		c.add(n.path+"/n", CodeJoinN, nil)
	case has:
		if branches, _ := n.fields["branches"].([]any); int(count) > len(branches) {
			c.add(n.path+"/n", CodeJoinN, nil)
		}
	}
}
