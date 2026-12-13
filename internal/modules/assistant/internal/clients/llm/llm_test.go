// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm_test

import (
	"testing"

	llm "github.com/bds421/rho-llm"

	rhollm "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func TestTheCatalogIsEveryProvidersChatModels(t *testing.T) {
	p, err := rhollm.New("anthropic")
	if err != nil {
		t.Fatal(err)
	}
	providers := p.Catalog().Providers()
	for _, name := range []string{"anthropic", "openai", "gemini", "mistral"} {
		if !providers[name] {
			t.Errorf("%s is missing", name)
		}
	}
	if providers[rhollm.Fake] {
		t.Error("the fake model is listed without AI_PROVIDER=fake")
	}
	for _, m := range p.Catalog().Models {
		info, ok := llm.GetModelInfo(m.ID)
		if !ok || !info.Capabilities.Supports(llm.CapabilityChat) || m.Label == "" {
			t.Errorf("model %+v: %+v", m, info)
		}
		if priced := info.InputPricePer1M > 0 && info.OutputPricePer1M > 0; m.Priced != priced {
			t.Errorf("model %s priced %v, want %v", m.ID, m.Priced, priced)
		}
	}
}

func TestAConfiguredProviderWithoutCatalogIsRefused(t *testing.T) {
	for _, name := range []string{"no-such-provider", "vllm"} {
		if _, err := rhollm.New(name); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// plainCall is a call with the system prompt "rules" and one empty
// message, which a test extends by what it checks.
func plainCall(provider, model string) runs.Call {
	return runs.Call{Provider: provider, Model: model, System: "rules", Messages: []runs.Message{{Text: "{}"}}, MaxTokens: 100}
}
