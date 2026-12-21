// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"encoding/json/v2"
	"strings"
)

// CommandOf is the slash command a definition's trigger registers, without
// the slash: its trigger's kind is command and its command a valid name;
// "" otherwise, also for a definition that does not parse. A command
// trigger without a command starts only by the web app's button and
// startWorkflowRun.
func CommandOf(raw []byte) string {
	var def struct {
		Trigger struct {
			Kind    string `json:"kind"`
			Command string `json:"command"`
		} `json:"trigger"`
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		return ""
	}
	if def.Trigger.Kind != "command" || !command.MatchString(def.Trigger.Command) {
		return ""
	}
	return def.Trigger.Command
}

// UsesText reports whether a definition names the trigger's text, the
// command's input after its name, so the menu hints at one.
func UsesText(raw []byte) bool { return strings.Contains(string(raw), "trigger.text") }

// TriggerKindOf is the kind of a stored definition's trigger, "" when it
// has none.
func TriggerKindOf(raw []byte) string {
	var def struct {
		Trigger struct {
			Kind string `json:"kind"`
		} `json:"trigger"`
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		return ""
	}
	return def.Trigger.Kind
}
