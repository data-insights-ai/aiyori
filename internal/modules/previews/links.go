// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previews

import (
	"net/url"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// maxURL bounds a link that gets a preview, as the column does.
const maxURL = 2048

// markdown parses a text as the web app renders it (GitHub Flavored
// Markdown), as chat parses it for mentions.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// linksOf is the first MaxPreviews distinct https links of a Markdown
// text, as the web app renders them: links and bare URLs in text, not in
// code, raw HTML, images or quotes; none to ownHost.
func linksOf(source, ownHost string) []string {
	src := []byte(source)
	doc := markdown.Parser().Parse(text.NewReader(src))
	var links []string
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || len(links) == MaxPreviews {
			return ast.WalkContinue, nil
		}
		var raw string
		switch n := n.(type) {
		case *ast.CodeSpan, *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock, *ast.RawHTML, *ast.Image, *ast.Blockquote:
			return ast.WalkSkipChildren, nil
		case *ast.AutoLink:
			raw = string(n.URL(src))
		case *ast.Link:
			raw = string(n.Destination)
		}
		if link, ok := previewable(raw, ownHost); ok && !slices.Contains(links, link) {
			links = append(links, link)
		}
		return ast.WalkContinue, nil
	})
	return links
}

// cardHosts are hosts whose links the web app shows as a card of its own,
// read for each reader in their name (a Google Drive file, meetings'
// getDriveFile), or that open only in the reader's own account (a Gmail
// link): a preview the server fetched would show Google's sign-in page
// to everyone, with the link's address in it.
var cardHosts = []string{"docs.google.com", "drive.google.com", "mail.google.com"}

// previewable accepts an absolute https URL with a host, no user
// information, not to ownHost or a host with a card of its own
// (cardHosts), and not looking like a single-use link (secretLink), whose
// GET could spend it.
func previewable(raw, ownHost string) (string, bool) {
	if raw == "" || len(raw) > maxURL {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || !plainHTTPS(u) || carded(u.Hostname(), ownHost) || secretLink(u) {
		return "", false
	}
	return u.String(), true
}

// plainHTTPS reports whether u is an https URL with a host and no user
// information.
func plainHTTPS(u *url.URL) bool {
	return u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

// carded reports whether host shows a card of its own: Aiyori itself
// (ownHost) or one of cardHosts.
func carded(host, ownHost string) bool {
	return strings.EqualFold(host, ownHost) || slices.Contains(cardHosts, strings.ToLower(host))
}
