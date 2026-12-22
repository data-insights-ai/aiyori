// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm_test

import (
	"context"
	"testing"

	llm "github.com/bds421/rho-llm"

	rhollm "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
)

func TestTheCatalogsEmbeddersEmbedAndChatNot(t *testing.T) {
	p, err := rhollm.New("anthropic")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Catalog().Embedders) == 0 {
		t.Fatal("no embedding model")
	}
	for _, m := range p.Catalog().Embedders {
		info, ok := llm.GetModelInfo(m.ID)
		if !ok || !info.Capabilities.Supports(llm.CapabilityEmbeddings) || info.Capabilities.Supports(llm.CapabilityChat) || m.Provider == rhollm.Fake {
			t.Errorf("embedder %+v: %+v", m, info)
		}
	}
}

func TestTheFakeEmbedderPutsTextsOfSharedWordsNear(t *testing.T) {
	p, err := rhollm.New(rhollm.Fake)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Catalog().Embedder(rhollm.Fake, rhollm.FakeEmbedder); !ok {
		t.Fatal("the fake embedder is not in the catalog")
	}
	vectors, usage, err := p.Embed(t.Context(), embeddings.EmbedCall{
		Provider: rhollm.Fake, Model: rhollm.FakeEmbedder, Inputs: []string{"the release date", "Release dates!", "lunch menu"},
	})
	if err != nil || len(vectors) != 3 || usage.InputTokens == 0 || usage.CostUSD <= 0 {
		t.Fatalf("%d vectors, usage %+v, %v", len(vectors), usage, err)
	}
	if near, far := dot(vectors[0], vectors[1]), dot(vectors[0], vectors[2]); near <= far {
		t.Errorf("similar %v, different %v", near, far)
	}
}

func TestAProviderAnswerMissingAnInputFails(t *testing.T) {
	client := &modality{resp: &llm.EmbeddingResponse{Embeddings: []llm.Embedding{{Index: 1, Vector: []float64{1, 0}}}, InputTokens: 4}}
	p, err := rhollm.New("openai", rhollm.WithModalityClient(func(llm.Config) (llm.ModalityClient, error) { return client, nil }))
	if err != nil {
		t.Fatal(err)
	}
	call := embeddings.EmbedCall{Provider: "openai", Model: "text-embedding-3-small", Secret: "sk", Inputs: []string{"a", "b"}}
	if _, _, err := p.Embed(t.Context(), call); err == nil {
		t.Error("an answer without the first input's vector was taken")
	}
	client.resp.Embeddings = append(client.resp.Embeddings, llm.Embedding{Index: 0, Vector: []float64{0, 1}})
	vectors, usage, err := p.Embed(t.Context(), call)
	if err != nil || vectors[0][1] != 1 || vectors[1][0] != 1 || usage.InputTokens != 4 || !client.closed {
		t.Errorf("vectors %v, usage %+v, closed %v: %v", vectors, usage, client.closed, err)
	}
}

func dot(a, b []float32) float32 {
	var s float32
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

// modality answers embeddings with resp, or fails with err.
type modality struct {
	llm.ModalityClient
	resp   *llm.EmbeddingResponse
	err    error
	closed bool
}

func (m *modality) GenerateEmbeddings(context.Context, llm.EmbeddingRequest) (*llm.EmbeddingResponse, error) {
	return m.resp, m.err
}

func (m *modality) Close() error {
	m.closed = true
	return nil
}
