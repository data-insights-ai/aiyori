// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the operations tagged "connector" of
// api/modules/connectors.yaml by calling the connectors service, and is
// the module's part of a person's data.
package httpapi

import (
	"errors"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// Handlers implements api.ConnectorsOperations.
type Handlers struct{ connectors *connectors.Service }

// NewHandlers returns the handlers on the service.
func NewHandlers(s *connectors.Service) *Handlers { return &Handlers{connectors: s} }

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, connectors.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, connectors.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, connectors.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, connectors.ErrConflict):
		return http.StatusConflict, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field or what is taken.
func Detail(err error) bool {
	return errors.Is(err, connectors.ErrInvalidInput) || errors.Is(err, connectors.ErrConflict)
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
