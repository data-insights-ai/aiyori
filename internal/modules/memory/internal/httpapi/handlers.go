// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the memory operations of api/openapi.yaml (tag
// "memory") by calling the memory service.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/notes"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/record"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Handlers implements the memory part of api.StrictServerInterface: the
// record's operations and the notes'.
type Handlers struct {
	record   *record.Service
	notes    *notes.Service
	runtimes identity.RuntimeTeller
}

// NewHandlers returns the handlers on the record and the notes; runtimes
// tell an external agent the caller manages from no agent, nil: none is.
func NewHandlers(r *record.Service, n *notes.Service, runtimes identity.RuntimeTeller) *Handlers {
	return &Handlers{record: r, notes: n, runtimes: runtimes}
}

// hosted is err of an operation only a hosted agent has (ADR 0040): an
// external agent the caller manages is identity.ErrWrongRuntime instead
// of not found; anyone else's and any other error stay as they are.
func (h *Handlers) hosted(ctx context.Context, agentID types.UUID, err error) error {
	return identity.OrWrongRuntime(ctx, h.runtimes, uuid.UUID(agentID), identity.RuntimeHosted, err, memory.ErrNotFound)
}

// Status maps a memory error to its HTTP status; false for any other
// error (chat's and reminders' are their adapters' to map).
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, memory.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, memory.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, memory.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, memory.ErrConflict):
		return http.StatusConflict, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a bound or the state that clashed, never a stored value.
func Detail(err error) bool {
	return errors.Is(err, memory.ErrInvalidInput) || errors.Is(err, memory.ErrConflict) || errors.Is(err, memory.ErrForbidden)
}

// ListChannelEntries implements api.StrictServerInterface.
func (h *Handlers) ListChannelEntries(ctx context.Context, r api.ListChannelEntriesRequestObject) (api.ListChannelEntriesResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, memory.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	var f memory.Filter
	if r.Params.State != nil {
		f.State = memory.State(*r.Params.State)
	}
	if r.Params.Kind != nil {
		f.Kind = memory.Kind(*r.Params.Kind)
	}
	f.Automation = r.Params.By != nil && *r.Params.By == api.ListChannelEntriesParamsByAutomation
	if r.Params.MessageId != nil {
		f.MessageID = uuid.UUID(*r.Params.MessageId)
	}
	f.Newest = r.Params.Order != nil && *r.Params.Order == api.ListChannelEntriesParamsOrderNewest
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	p, err := h.record.Entries(ctx, uuid.UUID(r.ChannelId), f, after, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListChannelEntries200JSONResponse{Items: toEntries(p.Items)}
	if p.Next != (uuid.UUID{}) {
		out.NextCursor = new(p.Next.String())
	}
	return out, nil
}

// ProposeChannelEntries implements api.StrictServerInterface.
func (h *Handlers) ProposeChannelEntries(ctx context.Context, r api.ProposeChannelEntriesRequestObject) (api.ProposeChannelEntriesResponseObject, error) {
	in := memory.Proposal{ChannelID: uuid.UUID(r.ChannelId), Entries: make([]memory.NewEntry, len(r.Body.Entries))}
	for i, e := range r.Body.Entries {
		in.Entries[i] = memory.NewEntry{
			Kind: memory.Kind(e.Kind), Text: e.Text, MessageID: uuid.UUID(e.MessageId), OwnerID: uuid.UUID(maybe.Value(e.OwnerId)), DueAt: maybe.Value(e.DueAt),
		}
	}
	entries, err := h.record.Propose(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.ProposeChannelEntries201JSONResponse{Items: toEntries(entries)}, nil
}

// ConfirmChannelEntry implements api.StrictServerInterface.
func (h *Handlers) ConfirmChannelEntry(ctx context.Context, r api.ConfirmChannelEntryRequestObject) (api.ConfirmChannelEntryResponseObject, error) {
	e, err := h.record.Confirm(ctx, uuid.UUID(r.EntryId), memory.Change{Text: r.Body.Text, OwnerID: optionalPtr(r.Body.OwnerId), DueAt: r.Body.DueAt})
	if err != nil {
		return nil, err
	}
	return api.ConfirmChannelEntry200JSONResponse(toEntry(e)), nil
}

// UpdateChannelEntry implements api.StrictServerInterface.
func (h *Handlers) UpdateChannelEntry(ctx context.Context, r api.UpdateChannelEntryRequestObject) (api.UpdateChannelEntryResponseObject, error) {
	e, err := h.record.Update(ctx, uuid.UUID(r.EntryId), memory.Change{
		Text: r.Body.Text, OwnerID: optionalPtr(r.Body.OwnerId), DueAt: r.Body.DueAt, Closed: r.Body.Closed,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateChannelEntry200JSONResponse(toEntry(e)), nil
}

// DeleteChannelEntry implements api.StrictServerInterface.
func (h *Handlers) DeleteChannelEntry(ctx context.Context, r api.DeleteChannelEntryRequestObject) (api.DeleteChannelEntryResponseObject, error) {
	if err := h.record.Delete(ctx, uuid.UUID(r.EntryId)); err != nil {
		return nil, err
	}
	return api.DeleteChannelEntry204Response{}, nil
}

func toEntries(entries []memory.Entry) []api.ChannelEntry {
	out := make([]api.ChannelEntry, len(entries))
	for i, e := range entries {
		out[i] = toEntry(e)
	}
	return out
}

func toEntry(e memory.Entry) api.ChannelEntry {
	out := api.ChannelEntry{
		Id: types.UUID(e.ID), ChannelId: types.UUID(e.ChannelID), Kind: api.ChannelEntryKind(e.Kind), State: api.ChannelEntryState(e.State),
		InEffect: e.InEffect(), Text: e.Text, MessageId: optionalID(e.MessageID), OwnerId: optionalID(e.OwnerID), DueAt: optionalTime(e.DueAt),
		Closed: e.Closed(), ClosedAt: optionalTime(e.ClosedAt), ProposedBy: optionalID(e.ProposedBy), RequestedBy: optionalID(e.RequestedBy),
		ConfirmedBy: optionalID(e.ConfirmedBy), ConfirmedAt: optionalTime(e.ConfirmedAt), CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
	if e.By.Kind != "" {
		out.By = &api.ChannelEntryBy{Kind: byKind(e.By.Kind), RunId: optionalID(e.By.RunID)}
	}
	if len(e.Foreign) == 0 {
		return out
	}
	foreign := make([]api.ChannelEntryForeignInput, len(e.Foreign))
	for i, f := range e.Foreign {
		foreign[i] = api.ChannelEntryForeignInput{Value: f.Value, From: []api.ChannelEntryInputOrigin{}}
		for _, o := range f.From {
			foreign[i].From = append(foreign[i].From, api.ChannelEntryInputOrigin{
				Kind: api.ChannelEntryInputOriginKind(o.Kind), Id: optionalText(o.ID),
			})
		}
	}
	out.ForeignInput = &foreign
	return out
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optionalPtr(id *types.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	return new(uuid.UUID(*id))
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

// byKind is what proposed an entry as the API names it: an assistant's
// run is an agent's (ADR 0040), which the table keeps as assistant.
func byKind(k memory.ByKind) api.ChannelEntryByKind {
	if k == memory.ByAssistant {
		return api.ChannelEntryByKindAgent
	}
	return api.ChannelEntryByKind(k)
}
