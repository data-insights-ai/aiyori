// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// readIn is what the module tools of the turns read, each once: those
// before a confirmation too, which the resumed run keeps.
func readIn(turns []runs.Turn) []module.ToolSource {
	var have []module.ToolSource
	for _, t := range turns {
		for _, res := range t.Results {
			for _, s := range res.Read {
				if (s.Link != "" || s.Name != "") && !slices.Contains(have, s) {
					have = append(have, s)
				}
			}
		}
	}
	return have
}

// withSources is an answer that names everything its module tools read
// (a file, a mail, a calendar): the model is told to link them, and those
// it did not are added at its end, since the conversation reads what the
// person's tools read. A source without a link (a calendar, a mail's
// file) is named unless the text names it.
func withSources(text string, read []module.ToolSource) string {
	var missing []string
	for _, s := range read {
		switch {
		case s.Link != "" && !strings.Contains(text, s.Link):
			missing = append(missing, "["+linkText.Replace(s.Name)+"]("+s.Link+")")
		case s.Link == "" && !strings.Contains(text, s.Name):
			missing = append(missing, linkText.Replace(s.Name))
		}
	}
	if len(missing) == 0 || strings.TrimSpace(text) == "" {
		return text
	}
	return strings.TrimRight(text, "\n") + "\n\n" + strings.Join(missing, " · ")
}

// linkText escapes a name as a Markdown link's text.
var linkText = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`)
