// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi is the holds module's HTTP adapter: the operations of
// api/modules/holds.yaml on the holds service and its export part, and
// the module's part of a person's data.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Handlers implements api.HoldsOperations.
type Handlers struct {
	holds   *holds.Service
	exports *export.Service
}

var _ api.HoldsOperations = (*Handlers)(nil)

// NewHandlers returns the operations on the service and its export part.
func NewHandlers(h *holds.Service, e *export.Service) *Handlers {
	return &Handlers{holds: h, exports: e}
}

// ListHolds implements api.HoldsOperations.
func (h *Handlers) ListHolds(ctx context.Context, r api.ListHoldsRequestObject) (api.ListHoldsResponseObject, error) {
	before := uuid.Max()
	if r.Params.Cursor != nil {
		id, err := uuid.Parse(*r.Params.Cursor)
		if err != nil {
			return nil, errors.Join(holds.ErrInvalidInput, errors.New("cursor: not a cursor of this list"))
		}
		before = id
	}
	limit := paging.Limit(maybe.Value(r.Params.Limit))
	list, err := h.holds.Holds(ctx, before, limit+1)
	if err != nil {
		return nil, err
	}
	more := len(list) > limit
	list = list[:min(limit, len(list))]
	var named []uuid.UUID
	for _, one := range list {
		named = append(named, one.Channels...)
	}
	channels, err := h.holds.Channels(ctx, named)
	if err != nil {
		return nil, err
	}
	out := api.HoldList{Items: make([]api.Hold, len(list))}
	for i, one := range list {
		out.Items[i] = holdOf(one, channels)
	}
	if more {
		next := list[len(list)-1].ID.String()
		out.NextCursor = &next
	}
	return api.ListHolds200JSONResponse(out), nil
}

// CreateHold implements api.HoldsOperations.
func (h *Handlers) CreateHold(ctx context.Context, r api.CreateHoldRequestObject) (api.CreateHoldResponseObject, error) {
	b := r.Body
	created, err := h.holds.Create(ctx, definition(b.Matter, b.Description, b.Custodians, b.Channels, b.From, b.To), b.Reason)
	if err != nil {
		return nil, err
	}
	a, err := h.answer(ctx, created)
	return api.CreateHold201JSONResponse(a), err
}

// GetHold implements api.HoldsOperations.
func (h *Handlers) GetHold(ctx context.Context, r api.GetHoldRequestObject) (api.GetHoldResponseObject, error) {
	one, err := h.holds.Hold(ctx, uuid.UUID(r.HoldId))
	if err != nil {
		return nil, err
	}
	a, err := h.answer(ctx, one)
	return api.GetHold200JSONResponse(a), err
}

// UpdateHold implements api.HoldsOperations.
func (h *Handlers) UpdateHold(ctx context.Context, r api.UpdateHoldRequestObject) (api.UpdateHoldResponseObject, error) {
	b := r.Body
	changed, err := h.holds.Update(ctx, uuid.UUID(r.HoldId), definition(b.Matter, b.Description, b.Custodians, b.Channels, b.From, b.To), b.Version, b.Reason)
	if err != nil {
		return nil, err
	}
	a, err := h.answer(ctx, changed)
	return api.UpdateHold200JSONResponse(a), err
}

// ReleaseHold implements api.HoldsOperations.
func (h *Handlers) ReleaseHold(ctx context.Context, r api.ReleaseHoldRequestObject) (api.ReleaseHoldResponseObject, error) {
	released, err := h.holds.Release(ctx, uuid.UUID(r.HoldId), r.Body.Reason)
	if err != nil {
		return nil, err
	}
	a, err := h.answer(ctx, released)
	return api.ReleaseHold200JSONResponse(a), err
}

// GetHoldSettings implements api.HoldsOperations.
func (h *Handlers) GetHoldSettings(ctx context.Context, _ api.GetHoldSettingsRequestObject) (api.GetHoldSettingsResponseObject, error) {
	s, err := h.holds.Settings(ctx)
	return api.GetHoldSettings200JSONResponse(settingsOf(s)), err
}

// SetHoldSettings implements api.HoldsOperations.
func (h *Handlers) SetHoldSettings(ctx context.Context, r api.SetHoldSettingsRequestObject) (api.SetHoldSettingsResponseObject, error) {
	s, err := h.holds.SetSettings(ctx, r.Body.EncryptedChannelsForbidden, r.Body.Reason)
	return api.SetHoldSettings200JSONResponse(settingsOf(s)), err
}

// SearchHoldChannels implements api.HoldsOperations.
func (h *Handlers) SearchHoldChannels(ctx context.Context, r api.SearchHoldChannelsRequestObject) (api.SearchHoldChannelsResponseObject, error) {
	found, err := h.holds.SearchChannels(ctx, maybe.Value(r.Params.Q), paging.Limit(maybe.Value(r.Params.Limit)))
	out := api.HoldChannelList{Items: make([]api.HoldChannel, len(found))}
	for i, c := range found {
		out.Items[i] = channelOf(c)
	}
	return api.SearchHoldChannels200JSONResponse(out), err
}

// answer is a hold in the contract's terms, with its channels' names.
func (h *Handlers) answer(ctx context.Context, one holds.Hold) (api.Hold, error) {
	channels, err := h.holds.Channels(ctx, one.Channels)
	return holdOf(one, channels), err
}

// holdOf is a hold with the names of channels it names.
func holdOf(one holds.Hold, channels []chat.Channel) api.Hold {
	out := api.Hold{
		Id: types.UUID(one.ID), Matter: one.Matter, Description: one.Description, Active: one.Active(), Version: one.Version,
		CreatedAt: one.CreatedAt, UpdatedAt: one.UpdatedAt, CreatedBy: idPtr(one.CreatedBy), ReleasedBy: idPtr(one.ReleasedBy),
		From: timePtr(one.From), To: timePtr(one.To), ReleasedAt: timePtr(one.ReleasedAt),
		Custodians: make([]api.HoldCustodian, len(one.Custodians)), Channels: make([]api.HoldChannel, len(one.Channels)),
	}
	for i, c := range one.Custodians {
		out.Custodians[i] = api.HoldCustodian{PersonId: types.UUID(c.PersonID), Name: c.Name, Email: c.Email}
	}
	for i, id := range one.Channels {
		out.Channels[i] = api.HoldChannel{Id: types.UUID(id), Kind: api.HoldChannelKindUnknown}
		if j := slices.IndexFunc(channels, func(c chat.Channel) bool { return c.ID == id }); j >= 0 {
			out.Channels[i] = channelOf(channels[j])
		}
	}
	return out
}

func channelOf(c chat.Channel) api.HoldChannel {
	kind := api.HoldChannelKindPublic
	if c.Kind == chat.KindPrivate {
		kind = api.HoldChannelKindPrivate
	}
	return api.HoldChannel{Id: types.UUID(c.ID), Name: c.Name, Kind: kind}
}

func settingsOf(s holds.Settings) api.HoldSettings {
	return api.HoldSettings{EncryptedChannelsForbidden: s.EncryptedChannelsForbidden, UpdatedBy: idPtr(s.UpdatedBy), UpdatedAt: timePtr(s.UpdatedAt)}
}

func definition(matter string, description *string, custodians, channels []types.UUID, from, to *time.Time) holds.Definition {
	return holds.Definition{
		Matter: matter, Description: maybe.Value(description),
		Custodians: ids(custodians), Channels: ids(channels), From: maybe.Value(from), To: maybe.Value(to),
	}
}

func ids(in []types.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(in))
	for i, id := range in {
		out[i] = uuid.UUID(id)
	}
	return out
}

// Status maps the module's errors to HTTP statuses.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, holds.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, holds.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, holds.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, holds.ErrConflict), errors.Is(err, export.ErrNotReady):
		return http.StatusConflict, true
	case errors.Is(err, export.ErrGone):
		return http.StatusGone, true
	}
	return 0, false
}

// Detail reports whether an error's text may be shown: it names the
// field or the state.
func Detail(err error) bool {
	return errors.Is(err, holds.ErrInvalidInput) || errors.Is(err, holds.ErrConflict) || errors.Is(err, holds.ErrForbidden) ||
		errors.Is(err, export.ErrNotReady) || errors.Is(err, export.ErrGone)
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func idPtr(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	u := types.UUID(id)
	return &u
}
