// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the scheduled messages module's operations
// (api/modules/scheduledmessages.yaml) and maps its errors.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

// Handlers implements api.ScheduledmessagesOperations. The summary asks the
// drafts and reminders modules for theirs.
type Handlers struct {
	service   *scheduledmessages.Service
	drafts    scheduledmessages.Drafts
	reminders scheduledmessages.Reminders
	// message shows a sent proposal as chat does (module.Core.Message).
	message func(context.Context, chat.MessageView) api.Message
}

var _ api.ScheduledmessagesOperations = (*Handlers)(nil)

// NewHandlers returns the handlers on the service, the summary's parts and
// chat's view of a message.
func NewHandlers(
	service *scheduledmessages.Service, d scheduledmessages.Drafts, r scheduledmessages.Reminders,
	message func(context.Context, chat.MessageView) api.Message,
) *Handlers {
	return &Handlers{service: service, drafts: d, reminders: r, message: message}
}

// Status maps a scheduled messages error to its HTTP status; false for any other
// error (chat's errors are chat's adapter's to map).
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, scheduledmessages.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, scheduledmessages.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, scheduledmessages.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, scheduledmessages.ErrConflict):
		return http.StatusConflict, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a limit or a scope, never a stored value.
func Detail(err error) bool {
	return errors.Is(err, scheduledmessages.ErrInvalidInput) || errors.Is(err, scheduledmessages.ErrConflict) || errors.Is(err, scheduledmessages.ErrForbidden)
}

func optionalID(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}

func fromAPI(in []types.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(in))
	for i, id := range in {
		out[i] = uuid.UUID(id)
	}
	return out
}

func toAPI(in []uuid.UUID) api.AttachmentIds {
	out := make(api.AttachmentIds, len(in))
	for i, id := range in {
		out[i] = types.UUID(id)
	}
	return out
}
