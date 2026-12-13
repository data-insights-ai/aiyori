// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the google module's operations
// (api/modules/google.yaml).
package httpapi

import (
	"errors"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/calendar"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/mymail"
)

// Handlers answer the google fragment's operations
// (api.GoogleOperations) through a person's calendars, Drive, documents
// and own mail.
type Handlers struct {
	calendar  *calendar.Service
	drive     *drive.Service
	documents *documents.Service
	myMail    *mymail.Service
}

// Parts are what the handlers answer through.
type Parts struct {
	Calendar  *calendar.Service
	Drive     *drive.Service
	Documents *documents.Service
	MyMail    *mymail.Service
}

// NewHandlers answers through p.
func NewHandlers(p Parts) *Handlers {
	return &Handlers{calendar: p.Calendar, drive: p.Drive, documents: p.Documents, myMail: p.MyMail}
}

var _ api.GoogleOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, google.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, google.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, google.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, google.ErrConflict):
		return http.StatusConflict, true
	case errors.Is(err, google.ErrUnavailable):
		return http.StatusBadGateway, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a clashing state or what Google did not do.
func Detail(err error) bool {
	return errors.Is(err, google.ErrInvalidInput) || errors.Is(err, google.ErrConflict) || errors.Is(err, google.ErrUnavailable)
}

// mapped is each of in as to makes it, for a response's items.
func mapped[T, U any](in []T, to func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = to(v)
	}
	return out
}
