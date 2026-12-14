// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the scanning module's operations
// (api/modules/scanning.yaml).
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning"
)

// Handlers answer the scanning fragment's operations (api.ScanningOperations).
type Handlers struct{ service *scanning.Service }

// NewHandlers answers through service.
func NewHandlers(service *scanning.Service) *Handlers { return &Handlers{service} }

var _ api.ScanningOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, scanning.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, scanning.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, scanning.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, or why a demo refuses.
func Detail(err error) bool {
	return errors.Is(err, scanning.ErrInvalidInput) || errors.Is(err, scanning.ErrForbidden)
}

// GetScanningSettings implements api.ScanningOperations.
func (h *Handlers) GetScanningSettings(ctx context.Context, _ api.GetScanningSettingsRequestObject) (api.GetScanningSettingsResponseObject, error) {
	s, err := h.service.Settings(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetScanningSettings200JSONResponse(toSettings(s)), nil
}

// UpdateScanningSettings implements api.ScanningOperations.
func (h *Handlers) UpdateScanningSettings(ctx context.Context, r api.UpdateScanningSettingsRequestObject) (api.UpdateScanningSettingsResponseObject, error) {
	ch := scanning.Change{
		Mode: (*scanning.Mode)(r.Body.Mode), URL: r.Body.Url, MaxSize: r.Body.MaxSize,
		OverLimit: (*scanning.OverLimit)(r.Body.OverLimit), Unreachable: (*scanning.Unreachable)(r.Body.Unreachable),
	}
	ch.BackfillPerMinute = r.Body.BackfillPerMinute
	if r.Body.ReleaseAfterMinutes != nil {
		ch.ReleaseAfter = new(time.Duration(*r.Body.ReleaseAfterMinutes) * time.Minute)
	}
	s, err := h.service.Update(ctx, ch)
	if err != nil {
		return nil, err
	}
	return api.UpdateScanningSettings200JSONResponse(toSettings(s)), nil
}

// toSettings leaves out what only an admin reads.
func toSettings(s scanning.Settings) api.ScanningSettings {
	out := api.ScanningSettings{Mode: api.ScanningMode(s.Mode), Host: s.Host, MaxSize: s.MaxSize, OverLimit: api.ScanningOverLimit(s.OverLimit)}
	if s.Full {
		out.Url, out.Unreachable = &s.URL, new(api.ScanningUnreachable(s.Unreachable))
		out.ReleaseAfterMinutes = new(int(s.ReleaseAfter / time.Minute))
		out.BackfillPerMinute, out.BackfillWaiting = &s.BackfillPerMinute, &s.BackfillWaiting
	}
	return out
}
