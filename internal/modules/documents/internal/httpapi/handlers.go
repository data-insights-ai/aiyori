// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the documents module's operations
// (api/modules/documents.yaml) and writes its part of a person's export.
package httpapi

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Handlers answer the documents fragment's operations
// (api.DocumentsOperations).
type Handlers struct{ service *documents.Service }

// NewHandlers answers through service.
func NewHandlers(service *documents.Service) *Handlers { return &Handlers{service: service} }

var _ api.DocumentsOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, documents.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, documents.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, documents.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, documents.ErrTooMany):
		return http.StatusTooManyRequests, true
	case errors.Is(err, documents.ErrConflict), errors.Is(err, documents.ErrStale), errors.Is(err, documents.ErrBehind),
		errors.Is(err, documents.ErrOutdated), errors.Is(err, documents.ErrNewer), errors.Is(err, documents.ErrUnsettled),
		errors.Is(err, documents.ErrStaleEpoch), errors.Is(err, documents.ErrChanged):
		return http.StatusConflict, true
	}
	return 0, false
}

// Types are the problem types of the module's own (module.Provides.Types).
var Types = []api.ProblemType{
	api.ProblemVersionStale, api.ProblemDocumentBehind, api.ProblemDocumentOutdated, api.ProblemDocumentNewer,
	api.ProblemDocumentUnsettled, api.ProblemStaleEpoch, api.ProblemDocumentBlocksChanged,
}

// Type names the conflicts a client acts on in ways of their own.
func Type(err error) (api.ProblemType, bool) {
	switch {
	case errors.Is(err, documents.ErrStale):
		return api.ProblemVersionStale, true
	case errors.Is(err, documents.ErrBehind):
		return api.ProblemDocumentBehind, true
	case errors.Is(err, documents.ErrOutdated):
		return api.ProblemDocumentOutdated, true
	case errors.Is(err, documents.ErrNewer):
		return api.ProblemDocumentNewer, true
	case errors.Is(err, documents.ErrUnsettled):
		return api.ProblemDocumentUnsettled, true
	case errors.Is(err, documents.ErrStaleEpoch):
		return api.ProblemStaleEpoch, true
	case errors.Is(err, documents.ErrChanged):
		return api.ProblemDocumentBlocksChanged, true
	}
	return api.ProblemType{}, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a bound or the rule a commit breaks, never text of a document.
func Detail(err error) bool {
	return errors.Is(err, documents.ErrInvalidInput) || errors.Is(err, documents.ErrConflict) || errors.Is(err, documents.ErrForbidden) ||
		errors.Is(err, documents.ErrChanged)
}

// ListDocuments implements api.DocumentsOperations.
func (h *Handlers) ListDocuments(ctx context.Context, r api.ListDocumentsRequestObject) (api.ListDocumentsResponseObject, error) {
	before, err := paging.Cursor(r.Params.Cursor, documents.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.service.List(ctx, uuid.UUID(r.ChannelId), before, maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.ListDocuments200JSONResponse{Items: make([]api.Document, len(page.Items))}
	for i, d := range page.Items {
		out.Items[i] = toDocument(d)
	}
	if page.Next != (uuid.UUID{}) {
		out.NextCursor = new(page.Next.String())
	}
	return out, nil
}

// CreateDocument implements api.DocumentsOperations.
func (h *Handlers) CreateDocument(ctx context.Context, r api.CreateDocumentRequestObject) (api.CreateDocumentResponseObject, error) {
	t, wrote, err := h.service.CreateDocument(ctx, documents.NewDocument{
		ChannelID: uuid.UUID(r.ChannelId), Title: r.Body.Title, Markdown: maybe.Value(r.Body.Markdown),
	})
	if err != nil {
		return nil, err
	}
	out, err := h.toText(t, api.GetDocumentParamsFormatJson)
	if !wrote.InEffect && !wrote.Rejected {
		out.SuggestionId = optionalID(wrote.EditID)
	}
	return api.CreateDocument201JSONResponse(out), err
}

// GetDocument implements api.DocumentsOperations.
func (h *Handlers) GetDocument(ctx context.Context, r api.GetDocumentRequestObject) (api.GetDocumentResponseObject, error) {
	t, err := h.service.Get(ctx, uuid.UUID(r.DocumentId))
	if err != nil {
		return nil, err
	}
	out, err := h.toText(t, maybe.Value(r.Params.Format))
	return api.GetDocument200JSONResponse(out), err
}

// UpdateDocument implements api.DocumentsOperations.
func (h *Handlers) UpdateDocument(ctx context.Context, r api.UpdateDocumentRequestObject) (api.UpdateDocumentResponseObject, error) {
	d, err := h.service.Rename(ctx, uuid.UUID(r.DocumentId), r.Body.Title)
	if err != nil {
		return nil, err
	}
	return api.UpdateDocument200JSONResponse(toDocument(d)), nil
}

// DeleteDocument implements api.DocumentsOperations.
func (h *Handlers) DeleteDocument(ctx context.Context, r api.DeleteDocumentRequestObject) (api.DeleteDocumentResponseObject, error) {
	if err := h.service.Delete(ctx, uuid.UUID(r.DocumentId)); err != nil {
		return nil, err
	}
	return api.DeleteDocument204Response{}, nil
}

// ListDocumentCommits implements api.DocumentsOperations.
func (h *Handlers) ListDocumentCommits(
	ctx context.Context, r api.ListDocumentCommitsRequestObject,
) (api.ListDocumentCommitsResponseObject, error) {
	after := r.Params.After
	if r.Params.Cursor != nil {
		v, err := strconv.Atoi(*r.Params.Cursor)
		if err != nil {
			return nil, paging.InvalidCursor(documents.ErrInvalidInput)
		}
		after = v
	}
	commits, more, err := h.service.Commits(ctx, uuid.UUID(r.DocumentId), after, paging.Limit(maybe.Value(r.Params.Limit)))
	if err != nil {
		return nil, err
	}
	items, err := toCommits(commits)
	out := api.ListDocumentCommits200JSONResponse{Items: items, Schema: documents.SchemaVersion}
	if more {
		out.NextCursor = new(strconv.Itoa(commits[len(commits)-1].Version))
	}
	return out, err
}

// SendDocumentCommit implements api.DocumentsOperations.
func (h *Handlers) SendDocumentCommit(ctx context.Context, r api.SendDocumentCommitRequestObject) (api.SendDocumentCommitResponseObject, error) {
	steps, err := json.Marshal(r.Body.Steps)
	if err != nil {
		return nil, fmt.Errorf("%w: steps", documents.ErrInvalidInput)
	}
	c, err := h.service.Send(ctx, uuid.UUID(r.DocumentId), documents.NewCommit{
		Version: r.Body.Version, Ref: uuid.UUID(r.Body.Ref), Schema: r.Body.Schema, Steps: jsontext.Value(steps),
	})
	if err != nil {
		return nil, err
	}
	out, err := toCommit(c)
	return api.SendDocumentCommit200JSONResponse(out), err
}

// ShowDocumentCaret implements api.DocumentsOperations.
func (h *Handlers) ShowDocumentCaret(ctx context.Context, r api.ShowDocumentCaretRequestObject) (api.ShowDocumentCaretResponseObject, error) {
	c := documents.Caret{Version: r.Body.Version, Left: r.Body.Selection == nil}
	if sel := r.Body.Selection; sel != nil {
		c.Anchor, c.Head = sel.Anchor, sel.Head
	}
	if err := h.service.Show(ctx, uuid.UUID(r.DocumentId), c); err != nil {
		return nil, err
	}
	return api.ShowDocumentCaret204Response{}, nil
}

// GetDocumentPolicy implements api.DocumentsOperations.
func (h *Handlers) GetDocumentPolicy(ctx context.Context, _ api.GetDocumentPolicyRequestObject) (api.GetDocumentPolicyResponseObject, error) {
	p, err := h.service.Policy(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetDocumentPolicy200JSONResponse(h.toPolicy(p)), nil
}

// SetDocumentPolicy implements api.DocumentsOperations.
func (h *Handlers) SetDocumentPolicy(ctx context.Context, r api.SetDocumentPolicyRequestObject) (api.SetDocumentPolicyResponseObject, error) {
	l := r.Body.Limits
	p, err := h.service.SetPolicy(ctx, documents.Policy{
		Version: r.Body.Version, Creators: documents.Creators(r.Body.Creators),
		Limits: documents.Limits{PerConversation: l.PerConversation, Blocks: l.Blocks, StateBytes: l.StateBytes, CommitBytes: l.CommitBytes},
	})
	if err != nil {
		return nil, err
	}
	return api.SetDocumentPolicy200JSONResponse(h.toPolicy(p)), nil
}

func (h *Handlers) toPolicy(p documents.Policy) api.DocumentPolicy {
	out := api.DocumentPolicy{
		Version: p.Version, Creators: api.DocumentCreators(p.Creators), Limits: toLimits(p.Limits), Ceilings: toLimits(h.service.Ceilings()),
		UpdatedBy: optionalID(p.UpdatedBy),
	}
	if !p.UpdatedAt.IsZero() {
		out.UpdatedAt = &p.UpdatedAt
	}
	return out
}

func toLimits(l documents.Limits) api.DocumentLimits {
	return api.DocumentLimits{PerConversation: l.PerConversation, Blocks: l.Blocks, StateBytes: l.StateBytes, CommitBytes: l.CommitBytes}
}

func toDocument(d documents.Document) api.Document {
	return api.Document{
		Id: types.UUID(d.ID), ChannelId: types.UUID(d.ChannelID), MessageId: types.UUID(d.MessageID), Title: d.Title, Version: d.Version,
		CreatedBy: optionalID(d.CreatedBy), UpdatedBy: optionalID(d.UpdatedBy), CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		Sealed:          toSealing(d.Sealed),
		ChannelDocument: d.ChannelDocument,
	}
}

func (h *Handlers) toText(t documents.Text, format api.GetDocumentParamsFormat) (api.DocumentWithText, error) {
	d := toDocument(t.Document)
	out := api.DocumentWithText{
		Id: d.Id, ChannelId: d.ChannelId, MessageId: d.MessageId, Title: d.Title, Version: d.Version, CreatedBy: d.CreatedBy,
		UpdatedBy: d.UpdatedBy, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		ChannelDocument: d.ChannelDocument, Schema: documents.SchemaVersion, Sealed: d.Sealed,
	}
	if t.Sealed != nil {
		return out, nil
	}
	switch format {
	case api.GetDocumentParamsFormatMarkdown:
		out.Markdown = new(h.service.Markdown(t.Tree))
		return out, nil
	case api.GetDocumentParamsFormatBlocks:
		out.Blocks = new(toBlocks(h.service.Outline(t.Tree)))
		return out, nil
	default:
		content, err := treeOf(t.Tree)
		out.Content = content
		return out, err
	}
}

func toCommit(c documents.Commit) (api.DocumentCommit, error) {
	out := api.DocumentCommit{Version: c.Version, Ref: types.UUID(c.Ref), Steps: []api.DocumentStep{}, By: optionalID(c.By), CreatedAt: c.At}
	if err := json.Unmarshal(c.Steps, &out.Steps); err != nil {
		return api.DocumentCommit{}, fmt.Errorf("read a commit's steps: %w", err)
	}
	return out, nil
}

func toCommits(commits []documents.Commit) ([]api.DocumentCommit, error) {
	out := make([]api.DocumentCommit, len(commits))
	for i, c := range commits {
		var err error
		if out[i], err = toCommit(c); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func optionalID(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}
