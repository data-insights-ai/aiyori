// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package names names the workflows Aiyori makes itself (the upgrade's
// copies, an assistant's schedule_task): from a text, and with a number
// after a name the channel or the person holds already.
package names

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Numbered is name, or name with " (n)" after it, within the longest name.
func Numbered(name string, n int) string {
	suffix := ""
	if n > 1 {
		suffix = fmt.Sprintf(" (%d)", n)
	}
	limit := workflows.MaxNameLen - utf8.RuneCountInString(suffix)
	if r := []rune(name); len(r) > limit {
		name = strings.TrimSpace(string(r[:limit]))
	}
	return name + suffix
}

// OfInstruction names a scheduled agent's workflow by the first line of
// its instruction.
func OfInstruction(instruction string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(instruction), "\n")
	if first == "" {
		return "Recurring task"
	}
	return first
}
