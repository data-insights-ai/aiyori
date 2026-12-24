// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// fillers are the workflows as the data sets they fill ask for them.
type fillers struct {
	store workflows.Store
	runs  *runs.Service
}

// OwnerOf implements datasets.Workflows.
func (f fillers) OwnerOf(ctx context.Context, workflowID uuid.UUID) (uuid.UUID, error) {
	w, err := f.store.Workflow(ctx, workflowID)
	if errors.Is(err, workflows.ErrNotFound) {
		return uuid.UUID{}, datasets.ErrNotFound
	}
	return w.OwnerID, err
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
