// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package web

// Result is one result of a web search (web_search, docs/explanation/agent-tools.md#the-workspace): the
// page's title and address, and what the search said of it.
type Result struct {
	Title   string `json:"title,omitzero"`
	URL     string `json:"url"`
	Snippet string `json:"snippet,omitzero"`
	Age     string `json:"age,omitzero"`
}

// Results are a search's results, and, from a provider's own search,
// its short answer from them.
type Results struct {
	Results []Result `json:"results"`
	Summary string   `json:"summary,omitzero"`
}

// Page is a page web_fetch read: where it ended after redirects, its
// type and title, and its text, cut at the bound (Cut).
type Page struct {
	URL         string `json:"url"`
	ContentType string `json:"contentType"`
	Title       string `json:"title,omitzero"`
	Text        string `json:"text"`
	Cut         bool   `json:"cut,omitzero"`
}
