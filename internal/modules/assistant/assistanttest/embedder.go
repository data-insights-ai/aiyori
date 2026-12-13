// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"slices"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Embedder is an assistant.Embedder whose vectors Vector makes; it fails
// with Err and keeps the inputs of each call.
type Embedder struct {
	mu     sync.Mutex
	Vector func(text string) []float32
	Err    error
	calls  [][]string
}

// Embed implements assistant.Embedder: each call costs a hundredth of a
// cent and reads a token per input.
func (e *Embedder) Embed(_ context.Context, c embeddings.EmbedCall) ([][]float32, runs.Usage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, slices.Clone(c.Inputs))
	usage := runs.Usage{Model: c.Model, InputTokens: len(c.Inputs), CostUSD: 0.0001}
	if e.Err != nil {
		return nil, usage, e.Err
	}
	out := make([][]float32, len(c.Inputs))
	for i, in := range c.Inputs {
		out[i] = e.Vector(in)
	}
	return out, usage, nil
}

// Calls returns the inputs of each call so far.
func (e *Embedder) Calls() [][]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.calls)
}
