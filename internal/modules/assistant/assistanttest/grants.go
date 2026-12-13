// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Grants are the runs' tool grants in memory, as the api writes them when
// it queues an answer and the internal routes read them. A woken run gets
// none here: no task or follow-up is kept beside them.
type Grants struct {
	mu     sync.Mutex
	grants map[uuid.UUID]runs.ToolGrant
}

// NewGrants returns no grant.
func NewGrants() *Grants { return &Grants{grants: map[uuid.UUID]runs.ToolGrant{}} }

// PutToolGrantTx implements the answer queue's Granter.
func (g *Grants) PutToolGrantTx(_ context.Context, runID uuid.UUID, grant runs.ToolGrant, _ time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	// Once, as the table keeps it: a retried job does not widen it.
	if _, ok := g.grants[runID]; !ok {
		g.grants[runID] = grant
	}
	return nil
}

// ExtendToolGrantTx implements the answer queue's Granter.
func (g *Grants) ExtendToolGrantTx(_ context.Context, runID uuid.UUID, until time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if grant, ok := g.grants[runID]; ok {
		grant.ExpiresAt = until
		g.grants[runID] = grant
	}
	return nil
}

// WakeGrantTx implements the answer queue's Granter: none.
func (*Grants) WakeGrantTx(context.Context, uuid.UUID) (runs.ToolGrant, bool, error) {
	return runs.ToolGrant{}, false, nil
}

// ToolGrant is the run's grant; assistant.ErrNotFound for a run without one.
func (g *Grants) ToolGrant(_ context.Context, runID uuid.UUID) (runs.ToolGrant, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	grant, ok := g.grants[runID]
	if !ok {
		return runs.ToolGrant{}, assistant.ErrNotFound
	}
	return grant, nil
}
