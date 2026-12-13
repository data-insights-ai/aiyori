// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
)

// ListInternalHosts implements api.StrictServerInterface.
func (h *Handlers) ListInternalHosts(ctx context.Context, _ api.ListInternalHostsRequestObject) (api.ListInternalHostsResponseObject, error) {
	list, err := h.parts.Hosts.List(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListInternalHosts200JSONResponse{Items: make([]api.InternalHost, len(list))}
	for n, host := range list {
		out.Items[n] = toHost(host)
	}
	return out, nil
}

// AllowInternalHost implements api.StrictServerInterface.
func (h *Handlers) AllowInternalHost(ctx context.Context, r api.AllowInternalHostRequestObject) (api.AllowInternalHostResponseObject, error) {
	host, err := h.parts.Hosts.Allow(ctx, r.Host)
	if err != nil {
		return nil, err
	}
	return api.AllowInternalHost200JSONResponse(toHost(host)), nil
}

// RemoveInternalHost implements api.StrictServerInterface.
func (h *Handlers) RemoveInternalHost(ctx context.Context, r api.RemoveInternalHostRequestObject) (api.RemoveInternalHostResponseObject, error) {
	if err := h.parts.Hosts.Remove(ctx, r.Host); err != nil {
		return nil, err
	}
	return api.RemoveInternalHost204Response{}, nil
}

func toHost(h hosts.Host) api.InternalHost {
	return api.InternalHost{Host: h.Name, Port: h.Port, CreatedBy: types.UUID(h.CreatedBy), CreatedAt: h.CreatedAt}
}
