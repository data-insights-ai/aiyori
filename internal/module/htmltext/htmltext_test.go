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

// The head ends where HTML says it does, its end tag left out or not: at
// the body, at the first element that has no place in a head, or at text.
func TestTheHeadEndsWithoutItsEndTag(t *testing.T) {
	for _, page := range []string{
		`<!doctype html><html><head><title>News</title><body><p>Hello</p></body></html>`,
		`<html><head><title>News</title><meta charset="utf-8"><style>p{}</style><p>Hello</p></html>`,
		`<head><title>News</title><script>steal()</script>Hello`,
		`<title>News</title><p>Hello`,
		`<head><title>News</title></head><head></head><p>Hello</p>`,
	} {
		text, title := htmltext.Text(page)
		if title != "News" || text != "Hello" {
			t.Errorf("text %q, title %q of %s", text, title, page)
		}
	}
}
