// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the demo's operation: starting a one-time
// visit, which identity's visitor accounts carry.
package httpapi

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Visits starts a visit; identity's service answers it.
type Visits interface {
	Demo() bool
	StartDemoVisit(ctx context.Context, userAgent string) (identity.SignedIn, error)
}

// Handlers implements api.DemoOperations.
type Handlers struct {
	visits  Visits
	signIns module.SignIns
}

// NewHandlers answers with visits, signing in as identity does.
func NewHandlers(visits Visits, signIns module.SignIns) *Handlers {
	return &Handlers{visits: visits, signIns: signIns}
}

// StartDemoVisit implements api.DemoOperations: 404 outside demo mode,
// 429 past the visit limits (identity's errors, which the core maps).
func (h *Handlers) StartDemoVisit(ctx context.Context, _ api.StartDemoVisitRequestObject) (api.StartDemoVisitResponseObject, error) {
	if !h.visits.Demo() {
		return nil, identity.ErrNotFound
	}
	signedIn, err := h.visits.StartDemoVisit(ctx, h.signIns.UserAgent(ctx))
	if err != nil {
		return nil, err
	}
	return api.StartDemoVisit200JSONResponse{SignedInJSONResponse: h.signIns.SignedIn(signedIn)}, nil
}
