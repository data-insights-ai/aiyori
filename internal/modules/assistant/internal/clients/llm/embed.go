// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	llm "github.com/bds421/rho-llm"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// WithModalityClient makes the provider embed through newClient instead
// of rho-llm's own; tests pass a fake.
func WithModalityClient(newClient func(llm.Config) (llm.ModalityClient, error)) Option {
	return func(p *Provider) { p.newModality = newClient }
}

// FakeEmbedder is the fake embedding model (AI_PROVIDER=fake): it hashes
// the words of a text into fakeDimensions, so texts that share words are
// near, without a network.
const FakeEmbedder = "fake-embed"

// fakeDimensions is the length of the fake's vectors.
const fakeDimensions = 64

var fakeEmbedders = []assistant.Model{
	{Provider: Fake, ID: FakeEmbedder, Label: "Fake embedding model (tests)", Priced: true, PricePer1M: 1},
}

// embeddingModels are the embedding models of every provider preset.
func embeddingModels() []assistant.Model {
	var out []assistant.Model
	for _, provider := range llm.Providers() {
		for _, m := range llm.ModelsByProvider(provider) {
			if m.Capabilities.Supports(llm.CapabilityEmbeddings) && !m.Capabilities.Supports(llm.CapabilityChat) {
				out = append(out, assistant.Model{
					Provider: provider, ID: m.ID, Label: cmp.Or(m.Label, m.ID), Priced: m.InputPricePer1M > 0,
					PricePer1M: m.InputPricePer1M, ContextWindow: m.ContextWindow,
				})
			}
		}
	}
	return out
}

// Embed implements assistant.Embedder: one request of rho-llm's
// embeddings with the key of the call's payer. Its cost is rho-llm's
// price of the input tokens the provider reports, or, when it reports
// none, of an estimate at estimateRunes a token, so a call is never paid
// short; a request the provider refused costs nothing (refused).
func (p *Provider) Embed(ctx context.Context, c embeddings.EmbedCall) ([][]float32, runs.Usage, error) {
	if c.Provider == Fake {
		return fakeEmbed(c.Inputs), fakeEmbedUsage(c.Inputs), nil
	}
	client, err := p.newModality(llm.Config{
		Provider: c.Provider, Model: c.Model, APIKey: string(c.Secret), Timeout: streamIdle, BlockPrivateBaseURL: true, MaxRetries: 3,
	})
	if err != nil {
		return nil, runs.Usage{}, fmt.Errorf("rho-llm modality client: %w", mapErr(err))
	}
	defer func() { _ = client.Close() }()
	resp, err := client.GenerateEmbeddings(ctx, llm.EmbeddingRequest{Model: c.Model, Input: c.Inputs})
	if refused(err) {
		return nil, runs.Usage{Model: c.Model}, mapErr(err)
	}
	if err != nil {
		return nil, estimateEmbed(c), mapErr(err)
	}
	out := make([][]float32, len(c.Inputs))
	for _, e := range resp.Embeddings {
		if e.Index < 0 || e.Index >= len(out) {
			return nil, estimateEmbed(c), fmt.Errorf("rho-llm: an embedding for input %d of %d", e.Index, len(out))
		}
		v := make([]float32, len(e.Vector))
		for i, x := range e.Vector {
			v[i] = float32(x)
		}
		out[e.Index] = v
	}
	if slices.ContainsFunc(out, func(v []float32) bool { return v == nil }) {
		return nil, estimateEmbed(c), fmt.Errorf("rho-llm: %d embeddings for %d inputs", len(resp.Embeddings), len(out))
	}
	if resp.InputTokens == 0 {
		return out, estimateEmbed(c), nil
	}
	model := cmp.Or(resp.Model, c.Model)
	return out, runs.Usage{Model: model, InputTokens: resp.InputTokens,
		CostUSD: llm.EstimateCost(llm.CostInput{Model: model, InputTokens: resp.InputTokens})}, nil
}

// estimateEmbed is a call's usage at estimateRunes a token.
func estimateEmbed(c embeddings.EmbedCall) runs.Usage {
	runes := 0
	for _, in := range c.Inputs {
		runes += utf8.RuneCountInString(in)
	}
	tokens := (runes + estimateRunes - 1) / estimateRunes
	return runs.Usage{Model: c.Model, InputTokens: tokens, CostUSD: llm.EstimateCost(llm.CostInput{Model: c.Model, InputTokens: tokens})}
}

// fakeEmbed hashes each lower-cased word's first five letters into a
// dimension and normalizes the vector.
func fakeEmbed(inputs []string) [][]float32 {
	out := make([][]float32, len(inputs))
	for i, in := range inputs {
		v := make([]float32, fakeDimensions)
		for _, w := range strings.FieldsFunc(strings.ToLower(in), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if r := []rune(w); len(r) > 5 {
				w = string(r[:5])
			}
			h := fnv.New32a()
			_, _ = h.Write([]byte(w))
			v[h.Sum32()%fakeDimensions]++
		}
		var norm float64
		for _, x := range v {
			norm += float64(x) * float64(x)
		}
		if norm > 0 {
			for j := range v {
				v[j] = float32(float64(v[j]) / math.Sqrt(norm))
			}
		}
		out[i] = v
	}
	return out
}

func fakeEmbedUsage(inputs []string) runs.Usage {
	u := estimateEmbed(embeddings.EmbedCall{Model: FakeEmbedder, Inputs: inputs})
	u.CostUSD = float64(u.InputTokens) * fakeInputPrice / 10
	return u
}
