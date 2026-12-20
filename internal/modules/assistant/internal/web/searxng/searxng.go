// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package searxng is web_search's configured backend (docs/explanation/agent-tools.md#the-workspace): a
// SearXNG instance the installation runs (AI_WEB_SEARCH_URL).
package searxng

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/web"
)

// The bounds of what a search gives the model; the egress client bounds
// its time and its answer.
const (
	maxResults = 10
	maxSnippet = 500
)

// Clients give the egress client of the one search host
// (egress.Client.Search).
type Clients interface {
	Search(host string, port int) *http.Client
}

// SearXNG searches with a SearXNG instance the installation runs
// (AI_WEB_SEARCH_URL), through its JSON API, with the egress client of
// that host: it follows no redirect, as the address is the operator's,
// never the model's.
type SearXNG struct {
	base   *url.URL
	client *http.Client
}

// New returns the backend at raw through clients, nil when raw is empty.
func New(raw string, clients Clients) (*SearXNG, error) {
	if raw == "" {
		return nil, nil //nolint:nilnil // none configured: web_search uses the provider's own or is not offered
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, redact.Safe("AI_WEB_SEARCH_URL is not http(s)://host[/path] without a user")
	}
	port, err := strconv.Atoi(cmp.Or(u.Port(), map[string]string{"http": "80", "https": "443"}[u.Scheme]))
	if err != nil || clients == nil {
		return nil, redact.Safe("AI_WEB_SEARCH_URL has no port, or no egress client")
	}
	return &SearXNG{base: u, client: clients.Search(u.Hostname(), port)}, nil
}

// Search asks the backend for query; the results are at most maxResults.
func (s *SearXNG) Search(ctx context.Context, query string) (web.Results, error) {
	u := s.base.JoinPath("search")
	u.RawQuery = url.Values{"q": {query}, "format": {"json"}, "safesearch": {"1"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return web.Results{}, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return web.Results{}, fmt.Errorf("web search: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return web.Results{}, fmt.Errorf("web search: status %d", resp.StatusCode)
	}
	var in struct {
		Results []struct {
			URL     string `json:"url"`
			Title   string `json:"title"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.UnmarshalRead(resp.Body, &in); err != nil {
		return web.Results{}, errors.Join(errors.New("web search: not its JSON"), err)
	}
	out := web.Results{Results: []web.Result{}}
	for _, r := range in.Results {
		if len(out.Results) >= maxResults {
			break
		}
		if u, err := url.Parse(r.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		out.Results = append(out.Results, web.Result{Title: cut(r.Title, 300), URL: r.URL, Snippet: cut(r.Content, maxSnippet)})
	}
	return out, nil
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
