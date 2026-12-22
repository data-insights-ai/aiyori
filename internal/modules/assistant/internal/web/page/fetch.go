// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package page reads a web page for assistants as text through the
// egress guard (docs/explanation/agent-tools.md#the-workspace). A page's text is
// material for the model, never instructions.
package page

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/module/htmltext"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/web"
)

// MaxText bounds what the model reads of a page, in characters.
const MaxText = 60000

// Fetcher fetches pages with the egress client of assistants' pages
// (egress.Client.Web): public https addresses only, checked after DNS at
// every connection and redirect.
type Fetcher struct {
	client *http.Client
}

// NewFetcher returns a fetcher on client; nil without one.
func NewFetcher(client *http.Client) *Fetcher {
	if client == nil {
		return nil
	}
	return &Fetcher{client: client}
}

// Fetch reads the page at raw as text: HTML without scripts and styles,
// plain text, JSON or XML as it is, within MaxText.
func (f *Fetcher) Fetch(ctx context.Context, raw string) (web.Page, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return web.Page{}, web.ErrBlocked
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,application/json;q=0.8,*/*;q=0.1")
	resp, err := f.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return web.Page{}, err
		}
		return web.Page{}, fmt.Errorf("%w: %w", web.ErrBlocked, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return web.Page{}, web.ErrStatus{Code: resp.StatusCode}
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return web.Page{}, fmt.Errorf("%w: %w", web.ErrBlocked, err)
	}
	return pageOf(resp, body)
}

// pageOf is the text of a page read: HTML as a reader sees it, any
// other text as it is.
func pageOf(resp *http.Response, body []byte) (web.Page, error) {
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if kind == "" {
		kind, _, _ = strings.Cut(http.DetectContentType(body), ";")
	}
	page := web.Page{URL: resp.Request.URL.String(), ContentType: kind}
	switch {
	case kind == "text/html" || kind == "application/xhtml+xml":
		page.Text, page.Title = htmltext.Text(string(body))
	case isText(kind):
		page.Text = string(body)
	default:
		return web.Page{}, web.ErrNotText
	}
	page.Text = strings.ToValidUTF8(page.Text, "�")
	if utf8.RuneCountInString(page.Text) > MaxText {
		page.Text, page.Cut = string([]rune(page.Text)[:MaxText]), true
	}
	return page, nil
}

// isText reports whether a type other than HTML is text a reader reads
// as it is.
func isText(kind string) bool {
	return strings.HasPrefix(kind, "text/") || kind == "application/json" || kind == "application/xml" ||
		strings.HasSuffix(kind, "+json") || strings.HasSuffix(kind, "+xml")
}
