// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package web is how assistants search the web (docs/explanation/agent-tools.md#the-workspace):
// the provider's own search where the run's provider has one, else the
// backend the installation configures. Pages are read by web/page, the
// backend is web/searxng.
package web

import (
	"context"
	"errors"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Backend is the configured search (searxng.SearXNG).
type Backend interface {
	Search(ctx context.Context, query string) (Results, error)
}

// NativeSearch is the provider's own search (the llm client's SearchWeb).
type NativeSearch interface {
	SearchWeb(ctx context.Context, c runs.Call, query string) (Results, runs.Usage, error)
}

// Search is web_search's searcher: the run's provider's own search where
// rho-llm runs it (Natively), else the configured backend; neither
// offers no web_search.
type Search struct {
	Native   NativeSearch
	Natively func(provider string) bool
	Backend  Backend
}

// Searches reports whether a run of provider can search.
func (s Search) Searches(provider string) bool {
	return s.Native != nil && s.Natively != nil && s.Natively(provider) || s.Backend != nil
}

// Search searches for query as the run c: with its provider, paid by its
// payer, or with the backend, which costs the run nothing.
func (s Search) Search(ctx context.Context, c runs.Call, query string) (Results, runs.Usage, error) {
	if s.Native != nil && s.Natively != nil && s.Natively(c.Provider) {
		return s.Native.SearchWeb(ctx, c, query)
	}
	if s.Backend == nil {
		return Results{}, runs.Usage{}, errors.New("web search: none configured")
	}
	r, err := s.Backend.Search(ctx, query)
	return r, runs.Usage{}, err
}

// The errors the model reads.
var (
	// ErrNotText: the page is no text, HTML, JSON or XML.
	ErrNotText = errors.New("web: not a page of text")
	// ErrBlocked: the egress guard refused the address (not public, not
	// https) or the page was larger than its bound.
	ErrBlocked = errors.New("web: the address is not reachable from here")
)

// ErrStatus is a page that answered with an error status.
type ErrStatus struct{ Code int }

func (e ErrStatus) Error() string { return fmt.Sprintf("web: the page answered %d", e.Code) }
