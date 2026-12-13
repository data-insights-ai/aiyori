// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package htmltext_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module/htmltext"
)

// A page's text is what a reader sees: no script, style or head, a line
// per block; a self-closing element hides nothing after it.
func TestAPagesTextIsWhatAReaderSees(t *testing.T) {
	text, title := htmltext.Text(`<html><head><title>News</title><style>p{}</style><script>steal()</script></head>` +
		`<body><svg/><h1>Today</h1><p>First   line</p><noscript>x</noscript><p>Second</p></body></html>`)
	if title != "News" || text != "Today\n\nFirst line\n\nSecond" {
		t.Errorf("text %q, title %q", text, title)
	}
}
