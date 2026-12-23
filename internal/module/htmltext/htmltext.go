// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package htmltext reads the text of an HTML page or mail, as a person
// would see it: a line per block, without scripts and styles, and the
// page's title apart.
package htmltext

import (
	"strings"

	"golang.org/x/net/html"
)

// blocks are the elements that end a line of text.
var blocks = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "tr": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"blockquote": true, "table": true, "pre": true, "section": true, "article": true, "header": true, "footer": true, "ul": true, "ol": true,
}

// skipped are the elements whose text a reader never sees. The head is
// none of them: its only text is the title's, and a page may leave out
// both </head> and <body>, so skipping it to its end would skip the page.
var skipped = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "svg": true, "iframe": true}

// Text is an HTML page's text, a line per block, without scripts and
// styles, and its title.
func Text(page string) (text, title string) {
	z := html.NewTokenizer(strings.NewReader(page))
	var r reader
	for {
		tok := z.Next()
		switch tok {
		case html.ErrorToken:
			return strings.TrimSpace(squeeze(r.b.String())), strings.TrimSpace(r.title)
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name, _ := z.TagName()
			r.tag(tok, string(name))
		case html.TextToken:
			r.text(strings.Join(strings.Fields(string(z.Text())), " "))
		}
	}
}

// reader is where Text is in a page: the text so far, the title, and how
// deep in elements a reader never sees.
type reader struct {
	b       strings.Builder
	title   string
	skip    int
	inTitle bool
}

func (r *reader) tag(tok html.TokenType, name string) {
	switch {
	case name == "title":
		r.inTitle = tok == html.StartTagToken
	// A self-closing one (<svg/>) has no end tag to leave it by.
	case skipped[name] && tok == html.StartTagToken:
		r.skip++
	case skipped[name] && tok == html.EndTagToken:
		r.skip = max(0, r.skip-1)
	case blocks[name]:
		r.b.WriteString("\n")
	}
}

func (r *reader) text(words string) {
	switch {
	case r.inTitle && r.title == "":
		r.title = words
	case r.skip == 0 && words != "":
		r.b.WriteString(words)
		r.b.WriteString(" ")
	}
}

// squeeze trims each line and keeps at most one empty line in a row.
func squeeze(s string) string {
	var out []string
	empty := false
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" && empty {
			continue
		}
		empty = line == ""
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
