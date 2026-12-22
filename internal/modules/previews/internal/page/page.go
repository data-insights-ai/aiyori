// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package page fetches the head of the page a link leads to and reads its
// preview from it, through the egress client the core hands the module
// (egress.Client.Previews), whose dialer checks every address at connect
// time (docs/adr/0013-egress.md).
package page

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bds421/rho-kit/security/v2/netutil"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/previews"
)

// The bounds of a link preview's fetch: the head of a page is enough,
// and what it gives is cut to what previews.links keeps.
const (
	maxPreviewRead = 256 << 10
	maxTitle       = 300
	maxDescription = 1000
	maxSiteName    = 100
)

// Fetcher implements previews.Fetcher.
type Fetcher struct{ client *http.Client }

// New returns a Fetcher on client, an egress client whose timeout bounds
// one fetch.
func New(client *http.Client) *Fetcher { return &Fetcher{client: client} }

// Fetch implements previews.Fetcher: one GET to a public https address,
// following at most three redirects the guard checks as the first,
// without cookies or credentials, whose HTML head gives the title,
// description and site name (Open Graph first, then <title> and the
// description meta tag). Nothing else is fetched: no image, no script, no
// page the first one links to. A page without a title, another type or a refused address
// is previews.ErrNoPreview; another answer than 2xx comes back with its
// status, for the retry policy to judge.
func (f *Fetcher) Fetch(ctx context.Context, raw string) (chat.LinkPreview, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return chat.LinkPreview{}, 0, fmt.Errorf("%w: %w", previews.ErrNoPreview, err)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := f.client.Do(req)
	if err != nil {
		if errors.Is(err, netutil.ErrEgressRefused) {
			return chat.LinkPreview{}, 0, fmt.Errorf("%w: %w", previews.ErrNoPreview, err)
		}
		return chat.LinkPreview{}, 0, err
	}
	defer func() { _ = resp.Body.Close() }() // read to its limit; nothing to report
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return chat.LinkPreview{}, resp.StatusCode, fmt.Errorf("preview: status %d", resp.StatusCode)
	}
	if !htmlType(resp.Header.Get("Content-Type")) {
		return chat.LinkPreview{}, resp.StatusCode, fmt.Errorf("%w: not HTML", previews.ErrNoPreview)
	}
	p := previewOf(io.LimitReader(resp.Body, maxPreviewRead), resp.Header.Get("Content-Type"))
	if p.Title == "" {
		return chat.LinkPreview{}, resp.StatusCode, fmt.Errorf("%w: no title", previews.ErrNoPreview)
	}
	return p, resp.StatusCode, nil
}

func htmlType(contentType string) bool {
	t, _, err := mime.ParseMediaType(contentType)
	return err == nil && (t == "text/html" || t == "application/xhtml+xml")
}

// previewOf is the preview of a page sent as contentType, in the encoding
// its header, a byte order mark or a meta tag names, as a browser finds it.
// The head is read once to know where it ends, so nothing after it is
// waited for, and again when it is not in UTF-8.
func previewOf(r io.Reader, contentType string) chat.LinkPreview {
	var raw bytes.Buffer
	p := headOf(io.TeeReader(r, &raw))
	enc, name, named := charset.DetermineEncoding(raw.Bytes(), contentType)
	// It judges the first kilobyte alone and takes windows-1252 for what
	// names nothing: a head that is all UTF-8 is UTF-8. A character may be
	// cut at the end of what was read, never before the last tag's.
	tags := raw.Bytes()[:bytes.LastIndexByte(raw.Bytes(), '>')+1]
	if name == "utf-8" || !named && name == "windows-1252" && utf8.Valid(tags) {
		return p
	}
	return headOf(enc.NewDecoder().Reader(&raw))
}

// head collects what a page's head says of it.
type head struct {
	ogTitle, title, ogDescription, description, siteName string
	inTitle                                              bool
}

// headOf reads an HTML document up to its body and returns its preview.
func headOf(r io.Reader) chat.LinkPreview {
	var h head
	z := html.NewTokenizer(r)
	for {
		switch z.Next() {
		case html.ErrorToken:
			return h.preview()
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			switch atom.Lookup(name) {
			case atom.Body:
				return h.preview()
			case atom.Title:
				h.inTitle = true
			case atom.Meta:
				if hasAttr {
					h.meta(z)
				}
			}
		case html.TextToken:
			if h.inTitle && h.title == "" {
				h.title = string(z.Text())
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); atom.Lookup(name) == atom.Head {
				return h.preview()
			}
			h.inTitle = false
		}
	}
}

// meta reads one meta tag's property or name and its content.
func (h *head) meta(z *html.Tokenizer) {
	var key, content string
	for more := true; more; {
		var k, v []byte
		k, v, more = z.TagAttr()
		switch string(k) {
		case "property", "name":
			key = strings.ToLower(string(v))
		case "content":
			content = string(v)
		}
	}
	switch key {
	case "og:title":
		h.ogTitle = content
	case "og:description":
		h.ogDescription = content
	case "description":
		h.description = content
	case "og:site_name":
		h.siteName = content
	}
}

func (h head) preview() chat.LinkPreview {
	return chat.LinkPreview{
		Title:       clean(first(h.ogTitle, h.title), maxTitle),
		Description: clean(first(h.ogDescription, h.description), maxDescription),
		SiteName:    clean(h.siteName, maxSiteName),
	}
}

func first(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// clean makes page text plain: valid UTF-8, no control characters, runs
// of white space as one space, at most limit characters.
func clean(s string, limit int) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:limit-1])) + "…"
}
