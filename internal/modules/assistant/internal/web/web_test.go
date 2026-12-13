// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package web_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/web"
)

type native struct{ calls int }

func (n *native) SearchWeb(context.Context, runs.Call, string) (web.Results, runs.Usage, error) {
	n.calls++
	return web.Results{}, runs.Usage{CostUSD: 0.01}, nil
}

// The provider's own search where it has one, else the backend; neither
// is no search.
func TestASearchPrefersTheProvidersOwn(t *testing.T) {
	n := &native{}
	s := web.Search{Native: n, Natively: func(p string) bool { return p == "anthropic" }}
	if !s.Searches("anthropic") || s.Searches("openai") {
		t.Error("searches where it cannot, or not where it can")
	}
	if _, usage, err := s.Search(t.Context(), runs.Call{Provider: "anthropic"}, "go"); err != nil || n.calls != 1 || usage.CostUSD != 0.01 {
		t.Errorf("native %d, %+v, %v", n.calls, usage, err)
	}
	if _, _, err := s.Search(t.Context(), runs.Call{Provider: "openai"}, "go"); err == nil {
		t.Error("a search without one")
	}
}
