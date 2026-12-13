// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the reminders module's operations
// (api/modules/reminders.yaml) and maps its errors.
package httpapi

import (
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// Handlers implements api.RemindersOperations.
type Handlers struct {
	service *reminders.Service
}

var _ api.RemindersOperations = (*Handlers)(nil)

// NewHandlers returns the handlers on the service.
func NewHandlers(service *reminders.Service) *Handlers { return &Handlers{service: service} }

// Status maps a reminders error to its HTTP status; false for any other
// error (chat's errors are chat's adapter's to map).
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, reminders.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, reminders.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, reminders.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, reminders.ErrConflict):
		return http.StatusConflict, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a limit or a scope, never a stored value.
func Detail(err error) bool {
	return errors.Is(err, reminders.ErrInvalidInput) || errors.Is(err, reminders.ErrConflict) || errors.Is(err, reminders.ErrForbidden)
}

func optionalID(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
