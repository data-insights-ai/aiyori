// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package switches

import (
	"context"
	"errors"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// Handlers answer listSwitches and setSwitch.
type Handlers struct{ service *Service }

// NewHandlers answers with service.
func NewHandlers(service *Service) *Handlers { return &Handlers{service: service} }

// ListSwitches implements api.StrictServerInterface.
func (h *Handlers) ListSwitches(ctx context.Context, _ api.ListSwitchesRequestObject) (api.ListSwitchesResponseObject, error) {
	states, err := h.service.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.Switch, len(states))
	for i, s := range states {
		items[i] = toSwitch(s)
	}
	return api.ListSwitches200JSONResponse{Items: items}, nil
}

// SetSwitch implements api.StrictServerInterface.
func (h *Handlers) SetSwitch(ctx context.Context, r api.SetSwitchRequestObject) (api.SetSwitchResponseObject, error) {
	s, err := h.service.Switch(ctx, r.Name, r.Body.On)
	if err != nil {
		return nil, err
	}
	return api.SetSwitch200JSONResponse(toSwitch(s)), nil
}

func toSwitch(s State) api.Switch {
	out := api.Switch{Name: s.Name, On: s.On, Forced: s.Forced}
	if s.Module != "" {
		out.Module = &s.Module
	}
	if !s.ChangedAt.IsZero() {
		out.ChangedAt = &s.ChangedAt
	}
	return out
}

// Status maps the package's errors: a switched-off module is 503, a
// switch no module declares 404, a module that is always on 409.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, ErrOff):
		return http.StatusServiceUnavailable, true
	case errors.Is(err, ErrUnknown):
		return http.StatusNotFound, true
	case errors.Is(err, ErrAlwaysOn):
		return http.StatusConflict, true
	}
	return 0, false
}

// Detail lets both name the switch.
func Detail(err error) bool {
	return errors.Is(err, ErrOff) || errors.Is(err, ErrUnknown) || errors.Is(err, ErrAlwaysOn)
}
