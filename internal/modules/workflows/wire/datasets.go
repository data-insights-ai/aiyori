// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// readScope is the scope an API key reads workflows with.
const readScope = "workflow:read"

// fillers are the workflows as the data sets they fill ask for them.
type fillers struct {
	store       workflows.Store
	definitions *workflows.Service
	runs        *runs.Service
}

// OwnerOf implements datasets.Workflows.
func (f fillers) OwnerOf(ctx context.Context, workflowID uuid.UUID) (uuid.UUID, error) {
	w, err := f.store.Workflow(ctx, workflowID)
	if errors.Is(err, workflows.ErrNotFound) {
		return uuid.UUID{}, datasets.ErrNotFound
	}
	return w.OwnerID, err
}

// NameOf implements datasets.Workflows: by the rule getWorkflow reads by, its
// scope of an API key included.
func (f fillers) NameOf(ctx context.Context, workflowID uuid.UUID) (string, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.Allows(readScope) {
		return "", err
	}
	w, err := f.definitions.Get(ctx, workflowID)
	if errors.Is(err, workflows.ErrNotFound) || errors.Is(err, workflows.ErrForbidden) {
		return "", nil
	}
	return w.Name, err
}

// Waits implements datasets.Workflows.
func (f fillers) Waits(ctx context.Context, effectID uuid.UUID) (bool, error) {
	_, err := f.store.RunAtStep(ctx, effectID)
	if errors.Is(err, workflows.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// WriteDecided implements datasets.Workflows.
func (f fillers) WriteDecided(ctx context.Context, effectID uuid.UUID) error {
	return f.runs.Decided(ctx, effectID)
}
