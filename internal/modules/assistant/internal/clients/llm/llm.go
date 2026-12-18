// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package llm answers assistant.Models from rho-llm's model registry
// (github.com/bds421/rho-llm), the chat models of every provider it has,
// and assistant.Writer with rho-llm's streaming client and the key of the
// call's payer. The provider "fake" (Fake) stands in for a real one in
// tests, and "scripted" (Scripted) on a demo instance without a key:
// neither calls the network, both ignore their key.
package llm

import (
	"cmp"
	"slices"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"
	llm "github.com/bds421/rho-llm"
	_ "github.com/bds421/rho-llm/provider" // registers rho-llm's provider adapters

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Provider is the catalog and the client of every provider.
type Provider struct {
	newClient   func(llm.Config) (llm.Client, error)
	fakeClient  llm.Client
	scripted    scriptedClient
	newModality func(llm.Config) (llm.ModalityClient, error)
	embedders   []assistant.Model
	models      []assistant.Model
}

// Option changes a Provider.
type Option func(*Provider)

// WithClient makes the provider call the model through newClient instead
// of rho-llm's own; tests pass rho-llm's MockClient.
func WithClient(newClient func(llm.Config) (llm.Client, error)) Option {
	return func(p *Provider) { p.newClient = newClient }
}

// WithFakeDelay makes the fake and the scripted provider wait d between
// the pieces of their answer, so a demo shows it streaming; tests leave
// it at 0.
func WithFakeDelay(d time.Duration) Option {
	return func(p *Provider) { p.fakeClient, p.scripted.delay = fakeClient{delay: d}, d }
}

// WithScriptedLanguage makes the scripted provider answer in language
// (en, de or es: DEMO_LANGUAGE); English otherwise.
func WithScriptedLanguage(language string) Option {
	return func(p *Provider) { p.scripted.language = language }
}

// New lists the chat models of every rho-llm provider. configured is
// AI_PROVIDER, the provider of the configured fallback key: it must be
// one of them, or Fake or Scripted, which add their model to the catalog.
func New(configured string, opts ...Option) (*Provider, error) {
	p := &Provider{newClient: llm.NewClient, newModality: llm.NewModalityClient, fakeClient: fakeClient{}, models: registryModels(), embedders: embeddingModels()}
	switch {
	case configured == Fake:
		p.models = append(fakeModels, p.models...)
		p.embedders = append(fakeEmbedders, p.embedders...)
	case configured == Scripted:
		p.models = append(slices.Clone(scriptedModels), p.models...)
	case !slices.ContainsFunc(p.models, func(m assistant.Model) bool { return m.Provider == configured }):
		return nil, redact.Safef("AI_PROVIDER: %q is no rho-llm provider with chat models", configured)
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

// Catalog implements assistant.Models.
func (p *Provider) Catalog() assistant.Catalog {
	return assistant.Catalog{Models: p.models, Embedders: p.embedders}
}

// registryModels are the chat models of every provider preset, by
// provider and id. A preset that shares another's catalog lists it too:
// a key belongs to a preset, so each needs its models.
func registryModels() []assistant.Model {
	var out []assistant.Model
	for _, provider := range llm.Providers() {
		for _, m := range llm.ModelsByProvider(provider) {
			if m.Capabilities.Supports(llm.CapabilityChat) {
				out = append(out, assistant.Model{
					Provider: provider, ID: m.ID, Label: cmp.Or(m.Label, m.ID), Priced: m.InputPricePer1M > 0 && m.OutputPricePer1M > 0,
					PricePer1M: m.InputPricePer1M + m.OutputPricePer1M, ContextWindow: m.ContextWindow,
				})
			}
		}
	}
	return out
}
