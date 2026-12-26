// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

// A workspace workflow's command may work in every channel and direct
// conversation (everywhere), as an admin's registered command did before
// 0.5.0 (docs/explanation/workflows.md, "Integrations, event rules and recurring tasks become
// workflows"): its leading calls and the post that answers the command
// run in the request, so the answer comes as the command's did.

import (
	"encoding/json/v2"
	"regexp"
)

// topStep is the path of a step at the top of the definition.
var topStep = regexp.MustCompile(`^/steps/\d+$`)

// checkCommand allows a visibility only with everywhere.
func checkCommand(n node, c *checker) {
	everywhere, _ := n.fields["everywhere"].(bool)
	c.everywhere, c.out.Everywhere = everywhere, everywhere
	if _, ok := n.fields["visibility"]; ok && !everywhere {
		c.add(n.path+"/visibility", CodeEverywhereCommand, nil)
	}
}

// checkAnswer allows a post that answers the command only with a command
// that works everywhere, at the top after nothing but calls: the steps
// that run in the request.
func checkAnswer(n node, c *checker) {
	if answer, _ := n.fields["answer"].(bool); !answer {
		return
	}
	switch {
	case !c.everywhere:
		c.add(n.path+"/answer", CodeEverywhereCommand, nil)
	case !topStep.MatchString(n.path) || c.pastCalls:
		c.add(n.path+"/answer", CodeAnswerFirst, nil)
	default:
		c.answered = true
	}
}

// passed notes a step at the top that is no call: no post after it
// answers the command.
func (c *checker) passed(path, kind string) {
	if topStep.MatchString(path) && kind != "call" {
		c.pastCalls = true
	}
}

// EverywhereOf reports whether a stored definition's command works
// everywhere, and who sees its answer: public or private.
func EverywhereOf(raw []byte) (bool, string) {
	var def struct {
		Trigger struct {
			Kind       string `json:"kind"`
			Everywhere bool   `json:"everywhere"`
			Visibility string `json:"visibility"`
		} `json:"trigger"`
	}
	if json.Unmarshal(raw, &def) != nil || def.Trigger.Kind != "command" || !def.Trigger.Everywhere {
		return false, ""
	}
	if def.Trigger.Visibility != "private" {
		return true, "public"
	}
	return true, "private"
}

// ArgumentHintOf is the hint a command trigger shows after its command
// in the composer's menu (argumentHint); "" when it sets none.
func ArgumentHintOf(raw []byte) string {
	var def struct {
		Trigger struct {
			ArgumentHint string `json:"argumentHint"`
		} `json:"trigger"`
	}
	if json.Unmarshal(raw, &def) != nil {
		return ""
	}
	return def.Trigger.ArgumentHint
}
