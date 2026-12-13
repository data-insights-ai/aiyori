// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	llm "github.com/bds421/rho-llm"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	rhollm "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// withMock is the catalog on rho-llm's MockClient, with the configuration
// the last client was built with.
func withMock(t *testing.T, mock *llm.MockClient) (*rhollm.Provider, *llm.Config) {
	t.Helper()
	var got llm.Config
	p, err := rhollm.New("anthropic", rhollm.WithClient(func(cfg llm.Config) (llm.Client, error) {
		got = cfg
		return mock, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	return p, &got
}

func collect(t *testing.T, p *rhollm.Provider, c runs.Call) (string, *runs.Usage, error) {
	t.Helper()
	var text strings.Builder
	var usage *runs.Usage
	for d, err := range p.Stream(t.Context(), c) {
		if d.Usage != nil {
			usage = d.Usage
		}
		if err != nil {
			return text.String(), usage, err
		}
		text.WriteString(d.Text)
	}
	return text.String(), usage, nil
}

func pricedModel(t *testing.T) string {
	t.Helper()
	p, _ := rhollm.New("anthropic")
	for _, m := range p.Catalog().Models {
		if m.Provider == "anthropic" && m.Priced {
			return m.ID
		}
	}
	t.Fatal("no priced anthropic model in rho-llm's registry")
	return ""
}

func TestTheCallKeepsRulesApartFromTheConversationAndOffersNoTools(t *testing.T) {
	model := pricedModel(t)
	mock := llm.NewMockClient("anthropic", model).PushStream(
		llm.StreamEvent{Type: llm.EventContent, Text: "Hello "},
		llm.StreamEvent{Type: llm.EventContent, Text: "there."},
		llm.StreamEvent{Type: llm.EventDone, StopReason: llm.StopMaxTokens, InputTokens: 1000, OutputTokens: 200, CacheReadTokens: 50},
	)
	p, cfg := withMock(t, mock)
	call := plainCall("anthropic", model)
	call.Secret, call.MaxTokens, call.Messages = "placeholder", 300, []runs.Message{{Text: `{"conversation":[]}`}}
	text, usage, err := collect(t, p, call)
	if err != nil || text != "Hello there." {
		t.Fatalf("%q, %v", text, err)
	}
	req, _ := mock.LastRequest()
	if req.System != "rules" || len(req.Tools) != 0 || len(req.ServerTools) != 0 || req.MaxTokens != 300 || len(req.Messages) != 1 ||
		req.Messages[0].Role != llm.RoleUser || req.Messages[0].Content[0].Text != `{"conversation":[]}` {
		t.Errorf("request %+v", req)
	}
	if cfg.APIKey != "placeholder" || cfg.Model != model || cfg.Provider != "anthropic" || !cfg.BlockPrivateBaseURL {
		t.Errorf("config %+v", cfg)
	}
	if usage == nil || usage.InputTokens != 1000 || usage.OutputTokens != 200 || usage.CacheReadTokens != 50 || !usage.CutOff || usage.CostUSD <= 0 {
		t.Errorf("usage %+v", usage)
	}
}

func TestProviderErrorsSayWhatWentWrong(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want error
	}{
		"auth":       {llm.NewAuthError("anthropic", "invalid x-api-key", 401), assistant.ErrKeyRejected},
		"overloaded": {llm.NewOverloadedError("anthropic", "overloaded"), assistant.ErrUnavailable},
		"rate limit": {llm.NewRateLimitError("anthropic", "slow down"), assistant.ErrUnavailable},
		"deadline":   {context.DeadlineExceeded, context.DeadlineExceeded},
	} {
		p, _ := withMock(t, llm.NewMockClient("anthropic", "m").PushError(tc.err))
		if _, _, err := collect(t, p, runs.Call{Provider: "anthropic", Model: "m", Secret: "placeholder"}); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheFakeProviderStreamsItsAnswerOrFailsOnRequest(t *testing.T) {
	p, err := rhollm.New(rhollm.Fake)
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := p.Catalog().Model(rhollm.Fake, "fake-small"); !ok || !m.Priced {
		t.Errorf("catalog without the fake model: %+v", m)
	}
	var pieces int
	for d, err := range p.Stream(t.Context(), runs.Call{Provider: rhollm.Fake, Model: "fake-small", Messages: []runs.Message{{Text: "hi"}}}) {
		if err != nil {
			t.Fatal(err)
		}
		if d.Text != "" {
			pieces++
		}
	}
	if pieces < 5 {
		t.Errorf("%d pieces: the fake does not stream", pieces)
	}
	text, usage, _ := collect(t, p, runs.Call{Provider: rhollm.Fake, Model: "fake-small", Messages: []runs.Message{{Text: "hi"}}})
	if text != rhollm.FakeAnswer || usage == nil || usage.OutputTokens == 0 || usage.CostUSD <= 0 {
		t.Errorf("%q, %+v", text, usage)
	}
	_, _, err = collect(t, p, runs.Call{Provider: rhollm.Fake, Model: "fake-small", Messages: []runs.Message{{Text: "please " + rhollm.FakeFailure}}})
	if !errors.Is(err, assistant.ErrUnavailable) {
		t.Errorf("fake failure: %v", err)
	}
}

// The estimate of a stopped call counts its prompt and text, at fewer
// characters a token than providers bill, and prices it: a priced model's
// and the fake's are never free.
func TestAnEstimateCountsThePromptAndPricesIt(t *testing.T) {
	p, _ := withMock(t, &llm.MockClient{})
	prompt := strings.Repeat("word ", 300)
	for _, c := range []runs.Call{
		{Provider: "anthropic", Model: pricedModel(t), System: "Be brief.", Messages: []runs.Message{{Text: prompt}}},
		{Provider: rhollm.Fake, Model: "fake-small", System: "Be brief.", Messages: []runs.Message{{Text: prompt}}},
	} {
		u := p.Estimate(c, "partial answer")
		if u.InputTokens < len(prompt)/4 || u.OutputTokens == 0 || u.CostUSD <= 0 {
			t.Errorf("%s: %+v", c.Provider, u)
		}
	}
}
