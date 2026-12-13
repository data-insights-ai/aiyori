// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the drafts module's operations
// (api/modules/drafts.yaml) and maps its errors.
package httpapi

import (
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
)

// Handlers implements api.DraftsOperations.
type Handlers struct {
	service *drafts.Service
}

var _ api.DraftsOperations = (*Handlers)(nil)

// NewHandlers returns the handlers on the service.
func NewHandlers(service *drafts.Service) *Handlers { return &Handlers{service: service} }

// Status maps a drafts error to its HTTP status; false for any other
// error (chat's errors are chat's adapter's to map).
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, drafts.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, drafts.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, drafts.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, drafts.ErrConflict):
		return http.StatusConflict, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a limit or a scope, never a stored value.
func Detail(err error) bool {
	return errors.Is(err, drafts.ErrInvalidInput) || errors.Is(err, drafts.ErrConflict) || errors.Is(err, drafts.ErrForbidden)
}

func optionalID(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
