// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the import operations of the "workspace" tag:
// uploading a Mattermost export, listing, reading, starting and deleting
// imports, and listing and mapping the people of one.
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
)

// Handlers implements the imports part of api.StrictServerInterface.
type Handlers struct {
	service *imports.Service
	people  *people.Service
}

// NewHandlers answers with the import's service and its People step.
func NewHandlers(service *imports.Service, p *people.Service) *Handlers {
	return &Handlers{service: service, people: p}
}

// CreateImport implements api.StrictServerInterface.
func (h *Handlers) CreateImport(ctx context.Context, r api.CreateImportRequestObject) (api.CreateImportResponseObject, error) {
	var length int64 // unknown for a chunked upload
	if r.Params.ContentLength != nil {
		length = *r.Params.ContentLength
	}
	run, err := h.service.Upload(ctx, r.Body, length)
	if err != nil {
		return nil, err
	}
	return api.CreateImport201JSONResponse(toImport(run)), nil
}

// ListImports implements api.StrictServerInterface.
func (h *Handlers) ListImports(ctx context.Context, r api.ListImportsRequestObject) (api.ListImportsResponseObject, error) {
	var before uuid.UUID
	if r.Params.Cursor != nil {
		id, err := uuid.Parse(*r.Params.Cursor)
		if err != nil {
			return nil, fmt.Errorf("%w: cursor: not a cursor of this list", imports.ErrInvalidInput)
		}
		before = id
	}
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	runs, more, err := h.service.Runs(ctx, before, limit)
	if err != nil {
		return nil, err
	}
	out := api.ImportList{Items: make([]api.Import, len(runs))}
	for i, run := range runs {
		out.Items[i] = toImport(run)
	}
	if more {
		next := runs[len(runs)-1].ID.String()
		out.NextCursor = &next
	}
	return api.ListImports200JSONResponse(out), nil
}

// GetImport implements api.StrictServerInterface.
func (h *Handlers) GetImport(ctx context.Context, r api.GetImportRequestObject) (api.GetImportResponseObject, error) {
	run, err := h.service.Run(ctx, uuid.UUID(r.ImportId))
	if err != nil {
		return nil, err
	}
	return api.GetImport200JSONResponse(toImport(run)), nil
}

// StartImport implements api.StrictServerInterface.
func (h *Handlers) StartImport(ctx context.Context, r api.StartImportRequestObject) (api.StartImportResponseObject, error) {
	var bots []string
	if r.Body.Bots != nil {
		bots = *r.Body.Bots
	}
	run, err := h.service.Start(ctx, uuid.UUID(r.ImportId), r.Body.Team, bots)
	if err != nil {
		return nil, err
	}
	return api.StartImport202JSONResponse(toImport(run)), nil
}

// DeleteImport implements api.StrictServerInterface.
func (h *Handlers) DeleteImport(ctx context.Context, r api.DeleteImportRequestObject) (api.DeleteImportResponseObject, error) {
	if err := h.service.Delete(ctx, uuid.UUID(r.ImportId)); err != nil {
		return nil, err
	}
	return api.DeleteImport204Response{}, nil
}

func toImport(r imports.Run) api.Import {
	c := r.Counts
	out := api.Import{
		Id: types.UUID(r.ID), State: api.ImportState(r.State), CreatedAt: r.CreatedAt, FinishedAt: r.FinishedAt, ArchiveSize: r.ArchiveSize,
		Teams: make([]api.ImportTeam, len(r.Teams)), Bots: make([]api.ImportBot, len(r.Bots)), LinesDone: r.LinesDone, LinesTotal: r.LinesTotal,
		Counts: api.ImportCounts{
			People: c.People, Matched: c.Matched, Removed: c.Removed, Bots: c.Bots, Channels: c.Channels, Conversations: c.Conversations, Messages: c.Messages,
			Reactions: c.Reactions, Pins: c.Pins, Saved: c.Saved, Files: c.Files, Emoji: c.Emoji, Skipped: c.Skipped, UnresolvedMentions: c.UnresolvedMentions,
		},
		Problems: make([]api.ImportProblem, len(r.Problems)),
	}
	if r.CreatedBy != nil {
		id := types.UUID(*r.CreatedBy)
		out.CreatedBy = &id
	}
	if r.Failure != "" {
		f := api.ImportFailure(r.Failure)
		out.Failure = &f
	}
	if r.Team != "" {
		out.Team = &r.Team
		bots := append([]string{}, r.ConfirmedBots...)
		out.ConfirmedBots = &bots
	}
	for i, t := range r.Teams {
		out.Teams[i] = api.ImportTeam{Name: t.Name, DisplayName: t.DisplayName}
	}
	for i, b := range r.Bots {
		out.Bots[i] = api.ImportBot{Username: b.Username, DisplayName: b.DisplayName}
	}
	for i, p := range r.Problems {
		out.Problems[i] = api.ImportProblem{Line: p.Line, Reason: api.ImportSkip(p.Reason)}
		if p.Name != "" {
			out.Problems[i].Name = &p.Name
		}
	}
	return out
}

// Status maps the module's errors to HTTP statuses.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, imports.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, imports.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, imports.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, imports.ErrConflict):
		return http.StatusConflict, true
	case errors.Is(err, imports.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, true
	}
	return 0, false
}

// Detail reports whether an error's text may be shown: it names the
// field, the state or the limit.
func Detail(err error) bool {
	return errors.Is(err, imports.ErrInvalidInput) || errors.Is(err, imports.ErrConflict) || errors.Is(err, imports.ErrTooLarge)
}
