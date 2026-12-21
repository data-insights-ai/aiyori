// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"cmp"
	"slices"
	"strings"
)

// A run has one position per open branch (docs/explanation/workflows.md, "Durable state"):
// Position is the run's own, and each branch of a parallel step the run
// started keeps where it is in the run's data, under BranchKey, as the
// run keeps its thread and its reminders there. The value is the path of
// the branch's step, or BranchEnded once it ended. The join drops a
// parallel step's branches.

// BranchEnded is a branch that ended with its last step.
const BranchEnded = "ended"

// branchPrefix starts the names under which a run keeps its branches.
const branchPrefix = "run.branch."

// BranchKey is the name in a run's data of the branch at path
// (/steps/2/branches/1).
func BranchKey(branch string) string { return branchPrefix + branch }

// BranchOfKey is the branch a name of the run's data keeps, if it keeps
// one.
func BranchOfKey(key string) (string, bool) { return strings.CutPrefix(key, branchPrefix) }

// Positions are the paths of the steps a run does next: its open
// branches', the innermost first, so a branch that ends lets its
// parallel step join in the same move, and the run's own last.
func (r Run) Positions() []string {
	var out []string
	for key, at := range r.Data {
		if _, ok := BranchOfKey(key); ok && strings.HasPrefix(at, "/") {
			out = append(out, at)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(strings.Count(b, "/branches/")-strings.Count(a, "/branches/"), strings.Compare(a, b))
	})
	if r.Position != "" {
		out = append(out, r.Position)
	}
	return out
}

// At reports whether the run does the step at path next: it is the run's
// position or an open branch's.
func (r Run) At(path string) bool {
	return path != "" && slices.Contains(r.Positions(), path)
}
