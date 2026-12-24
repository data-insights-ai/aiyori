// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package names names the workflows Aiyori makes itself (the upgrade's
// copies, an assistant's schedule_task) from a text.
package names

import "strings"

// OfInstruction names a scheduled agent's workflow by the first line of
// its instruction.
func OfInstruction(instruction string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(instruction), "\n")
	if first == "" {
		return "Recurring task"
	}
	return first
}
