// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package callquestion_test

import (
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/callquestion"
)

// No name, input or address of the call ends its code, so none reads as
// part of the question.
func TestNoValueLeavesItsCode(t *testing.T) {
	c := connectors.Call{Input: map[string]string{"text": "```\n<@channel>"}}
	c.Tool, c.Recipients = "cre`ate\nnow", []string{"<@all>"}
	text, err := callquestion.Text("en", "Tick`ets", c)
	if err != nil || strings.Contains(text, "<@") || strings.Count(text, "\n```") != 2 {
		t.Errorf("%s, %v", text, err)
	}
	for _, part := range []string{"May this workflow", "`cre'ate now`", "`Tick'ets`", "`‹@all›`"} {
		if !strings.Contains(text, part) {
			t.Errorf("misses %s: %s", part, text)
		}
	}
	if a := callquestion.Actions("en"); len(a) != 2 || a[0] != "Allow" {
		t.Errorf("the buttons: %v", a)
	}
}
