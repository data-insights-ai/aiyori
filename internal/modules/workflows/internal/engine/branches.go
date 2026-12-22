// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"strconv"
	"strings"
)

// A parallel step runs its branches side by side (docs/explanation/workflows.md, "Steps"): a
// branch is named by its path (/steps/2/branches/1) and goes through its
// own steps; Next gives "" at a branch's end, where the parallel step
// joins.

// Branches are the paths of the branches of the parallel step at path,
// in order; none for another step.
func (p Program) Branches(path string) []string {
	st, err := p.Step(path)
	if err != nil || st.Kind != "parallel" {
		return nil
	}
	items, _ := st.Fields["branches"].([]any)
	out := make([]string, len(items))
	for i := range items {
		out[i] = path + "/branches/" + strconv.Itoa(i)
	}
	return out
}

// FirstOf is the path of the first step of the branch at branch, or ""
// for a branch without steps.
func (p Program) FirstOf(branch string) string {
	first := branch + "/steps/0"
	if _, err := p.Step(first); err != nil {
		return ""
	}
	return first
}

// BranchOf is the path of the innermost branch the step at path is in,
// or "" for a step outside every branch.
func BranchOf(path string) string {
	i := strings.LastIndex(path, "/branches/")
	if i < 0 {
		return ""
	}
	rest := path[i+len("/branches/"):]
	n := strings.IndexByte(rest, '/')
	if n < 0 {
		return ""
	}
	return path[:i+len("/branches/")+n]
}

// Joined reports whether a parallel step with these fields joins once
// ended of its total branches ended: all of them (the default), any one,
// or n of them.
func Joined(fields map[string]any, ended, total int) bool {
	switch fields["join"] {
	case "any":
		return ended >= 1
	case "n":
		n, _ := fields["n"].(float64)
		return ended >= min(int(n), total)
	}
	return ended >= total
}
