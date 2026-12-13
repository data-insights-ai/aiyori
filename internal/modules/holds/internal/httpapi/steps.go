// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
)

// ListHoldSteps implements api.HoldsOperations.
func (h *Handlers) ListHoldSteps(ctx context.Context, r api.ListHoldStepsRequestObject) (api.ListHoldStepsResponseObject, error) {
	steps, err := h.holds.Steps(ctx, uuid.UUID(r.HoldId))
	return api.ListHoldSteps200JSONResponse(stepsOf(steps)), err
}

// ListHoldSettingsSteps implements api.HoldsOperations.
func (h *Handlers) ListHoldSettingsSteps(ctx context.Context, _ api.ListHoldSettingsStepsRequestObject) (api.ListHoldSettingsStepsResponseObject, error) {
	steps, err := h.holds.Steps(ctx, uuid.UUID{})
	return api.ListHoldSettingsSteps200JSONResponse(stepsOf(steps)), err
}

func stepsOf(steps []holds.Step) api.HoldStepList {
	out := api.HoldStepList{Items: make([]api.HoldStep, len(steps))}
	for i, st := range steps {
		out.Items[i] = api.HoldStep{
			Id: types.UUID(st.ID), Action: string(st.Action), ActorId: idPtr(st.ActorID), Reason: st.Reason, ExportId: idPtr(st.ExportID), At: st.At,
		}
	}
	return out
}
