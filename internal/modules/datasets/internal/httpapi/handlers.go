// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the datasets module's operations
// (api/modules/datasets.yaml), its proposals, its part of a person's data
// and of a legal hold's export.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Handlers answer the datasets fragment's operations
// (api.DatasetsOperations).
type Handlers struct{ service *datasets.Service }

// NewHandlers answers through service.
func NewHandlers(service *datasets.Service) *Handlers { return &Handlers{service: service} }

var _ api.DatasetsOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, datasets.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, datasets.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, datasets.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, datasets.ErrTooMany):
		return http.StatusTooManyRequests, true
	case errors.Is(err, datasets.ErrConflict), errors.Is(err, datasets.ErrStale), errors.Is(err, datasets.ErrAgreement),
		errors.Is(err, datasets.ErrConnection):
		return http.StatusConflict, true
	}
	return 0, false
}

// Types are the problem types of the module's own (module.Provides.Types).
var Types = []api.ProblemType{api.ProblemVersionStale, api.ProblemDataSetAgreement, api.ProblemDataSetConnection}

// Type names the conflicts a client acts on in ways of their own.
func Type(err error) (api.ProblemType, bool) {
	switch {
	case errors.Is(err, datasets.ErrStale):
		return api.ProblemVersionStale, true
	case errors.Is(err, datasets.ErrAgreement):
		return api.ProblemDataSetAgreement, true
	case errors.Is(err, datasets.ErrConnection):
		return api.ProblemDataSetConnection, true
	}
	return api.ProblemType{}, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a bound or a column of the request, never a cell or, to someone
// outside its readers, a data set's name.
func Detail(err error) bool {
	return errors.Is(err, datasets.ErrInvalidInput) || errors.Is(err, datasets.ErrConflict) || errors.Is(err, datasets.ErrForbidden) ||
		errors.Is(err, datasets.ErrTooMany)
}

// ListDataSets implements api.DatasetsOperations.
func (h *Handlers) ListDataSets(ctx context.Context, r api.ListDataSetsRequestObject) (api.ListDataSetsResponseObject, error) {
	items, next, err := pageOf(ctx, h.service.List, uuid.UUID(r.ChannelId), r.Params.Cursor, r.Params.Limit, toDataSet)
	if err != nil {
		return nil, err
	}
	return api.ListDataSets200JSONResponse{Items: items, NextCursor: next}, nil
}

// pageOf is the page of list behind a request's cursor, each item as to
// has it, and the next cursor.
func pageOf[T, V any](
	ctx context.Context, list func(ctx context.Context, of, before uuid.UUID, limit int) (chat.Page[T], error),
	of uuid.UUID, cursor *string, limit *int, to func(T) V,
) ([]V, *string, error) {
	before, err := paging.Cursor(cursor, datasets.ErrInvalidInput)
	if err != nil {
		return nil, nil, err
	}
	page, err := list(ctx, of, before, maybe.Value(limit))
	if err != nil {
		return nil, nil, err
	}
	out := make([]V, len(page.Items))
	for i, item := range page.Items {
		out[i] = to(item)
	}
	if page.Next == (uuid.UUID{}) {
		return out, nil, nil
	}
	return out, new(page.Next.String()), nil
}

// CreateDataSet implements api.DatasetsOperations.
func (h *Handlers) CreateDataSet(ctx context.Context, r api.CreateDataSetRequestObject) (api.CreateDataSetResponseObject, error) {
	in := datasets.New{Name: r.Body.Name, Columns: columnsOf(r.Body.Columns), Key: maybe.Value(r.Body.KeyColumn)}
	in.Audience, in.Source = datasets.Audience(maybe.Value(r.Body.Audience)), sourceOf(r.Body.Source)
	in.People, in.Groups = readersOf(r.Body.Readers)
	v, err := h.service.Create(ctx, uuid.UUID(r.ChannelId), in)
	if err != nil {
		return nil, err
	}
	return api.CreateDataSet201JSONResponse(toDataSet(v)), nil
}

// GetDataSet implements api.DatasetsOperations.
func (h *Handlers) GetDataSet(ctx context.Context, r api.GetDataSetRequestObject) (api.GetDataSetResponseObject, error) {
	v, err := h.service.Get(ctx, uuid.UUID(r.DataSetId))
	if err != nil {
		return nil, err
	}
	return api.GetDataSet200JSONResponse(toDataSet(v)), nil
}

// UpdateDataSet implements api.DatasetsOperations.
func (h *Handlers) UpdateDataSet(ctx context.Context, r api.UpdateDataSetRequestObject) (api.UpdateDataSetResponseObject, error) {
	ch := datasets.Change{
		Version: r.Body.Version, Name: r.Body.Name, Key: r.Body.KeyColumn, Audience: (*datasets.Audience)(r.Body.Audience),
		Readers: r.Body.Readers != nil, Source: sourceOf(r.Body.Source),
	}
	if r.Body.Columns != nil {
		ch.Columns = columnsOf(*r.Body.Columns)
	}
	ch.People, ch.Groups = readersOf(r.Body.Readers)
	v, err := h.service.Update(ctx, uuid.UUID(r.DataSetId), ch)
	if err != nil {
		return nil, err
	}
	return api.UpdateDataSet200JSONResponse(toDataSet(v)), nil
}

// DeleteDataSet implements api.DatasetsOperations.
func (h *Handlers) DeleteDataSet(ctx context.Context, r api.DeleteDataSetRequestObject) (api.DeleteDataSetResponseObject, error) {
	if err := h.service.Delete(ctx, uuid.UUID(r.DataSetId)); err != nil {
		return nil, err
	}
	return api.DeleteDataSet204Response{}, nil
}

// ListDataSetRows implements api.DatasetsOperations.
func (h *Handlers) ListDataSetRows(ctx context.Context, r api.ListDataSetRowsRequestObject) (api.ListDataSetRowsResponseObject, error) {
	items, next, err := pageOf(ctx, h.service.Rows, uuid.UUID(r.DataSetId), r.Params.Cursor, r.Params.Limit, toRow)
	if err != nil {
		return nil, err
	}
	return api.ListDataSetRows200JSONResponse{Items: items, NextCursor: next}, nil
}

// WriteDataSetRows implements api.DatasetsOperations.
func (h *Handlers) WriteDataSetRows(ctx context.Context, r api.WriteDataSetRowsRequestObject) (api.WriteDataSetRowsResponseObject, error) {
	rows := make([]map[string]any, len(r.Body.Rows))
	for i, cells := range r.Body.Rows {
		rows[i] = cells
	}
	at, err := h.service.Write(ctx, uuid.UUID(r.DataSetId), rows)
	if err != nil {
		return nil, err
	}
	return api.WriteDataSetRows200JSONResponse{Rows: len(rows), WrittenAt: at}, nil
}

// AgreeToDataSetSource implements api.DatasetsOperations.
func (h *Handlers) AgreeToDataSetSource(
	ctx context.Context, r api.AgreeToDataSetSourceRequestObject,
) (api.AgreeToDataSetSourceResponseObject, error) {
	v, err := h.service.Agree(ctx, uuid.UUID(r.DataSetId), r.Body.Tool, r.Body.Arguments)
	if err != nil {
		return nil, err
	}
	return api.AgreeToDataSetSource200JSONResponse(toDataSet(v)), nil
}

// AgreeToDataSetReaders implements api.DatasetsOperations.
func (h *Handlers) AgreeToDataSetReaders(
	ctx context.Context, r api.AgreeToDataSetReadersRequestObject,
) (api.AgreeToDataSetReadersResponseObject, error) {
	v, err := h.service.Reattach(ctx, uuid.UUID(r.DataSetId), uuid.UUID(r.WorkflowId), r.Body.Version)
	if err != nil {
		return nil, err
	}
	return api.AgreeToDataSetReaders200JSONResponse(toDataSet(v)), nil
}

// ListDataSetTools implements api.DatasetsOperations.
func (h *Handlers) ListDataSetTools(ctx context.Context, _ api.ListDataSetToolsRequestObject) (api.ListDataSetToolsResponseObject, error) {
	tools, err := h.service.Tools(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListDataSetTools200JSONResponse{Items: make([]api.DataSetTool, len(tools))}
	for i, t := range tools {
		out.Items[i] = api.DataSetTool{Name: t.Name, Description: t.Description, Group: t.Group, Released: t.Released}
		if t.Schema != nil {
			out.Items[i].InputSchema = &t.Schema
		}
	}
	return out, nil
}

// GetDataSetPolicy implements api.DatasetsOperations.
func (h *Handlers) GetDataSetPolicy(ctx context.Context, _ api.GetDataSetPolicyRequestObject) (api.GetDataSetPolicyResponseObject, error) {
	p, err := h.service.Policy(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetDataSetPolicy200JSONResponse(h.toPolicy(p)), nil
}

// SetDataSetPolicy implements api.DatasetsOperations.
func (h *Handlers) SetDataSetPolicy(ctx context.Context, r api.SetDataSetPolicyRequestObject) (api.SetDataSetPolicyResponseObject, error) {
	l := r.Body.Limits
	p, err := h.service.SetPolicy(ctx, datasets.Policy{
		Version: r.Body.Version, Tools: r.Body.Tools, Limits: datasets.Limits{PerChannel: l.PerChannel, Rows: l.Rows, WritesPerMinute: l.WritesPerMinute},
	})
	if err != nil {
		return nil, err
	}
	return api.SetDataSetPolicy200JSONResponse(h.toPolicy(p)), nil
}
