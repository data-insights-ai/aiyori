// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListHoldExports implements api.HoldsOperations.
func (h *Handlers) ListHoldExports(ctx context.Context, r api.ListHoldExportsRequestObject) (api.ListHoldExportsResponseObject, error) {
	list, err := h.exports.Exports(ctx, uuid.UUID(r.HoldId), paging.Limit(maybe.Value(r.Params.Limit)))
	out := api.HoldExportList{Items: make([]api.HoldExport, len(list))}
	for i, e := range list {
		out.Items[i] = exportOf(e)
	}
	return api.ListHoldExports200JSONResponse(out), err
}

// CreateHoldExport implements api.HoldsOperations.
func (h *Handlers) CreateHoldExport(ctx context.Context, r api.CreateHoldExportRequestObject) (api.CreateHoldExportResponseObject, error) {
	e, err := h.exports.Request(ctx, uuid.UUID(r.HoldId), r.Body.Reason)
	return api.CreateHoldExport202JSONResponse(exportOf(e)), err
}

// GetHoldExport implements api.HoldsOperations.
func (h *Handlers) GetHoldExport(ctx context.Context, r api.GetHoldExportRequestObject) (api.GetHoldExportResponseObject, error) {
	e, err := h.exports.Export(ctx, uuid.UUID(r.HoldId), uuid.UUID(r.ExportId))
	return api.GetHoldExport200JSONResponse(exportOf(e)), err
}

// DownloadHoldExport implements api.HoldsOperations: the zip, whose
// parts go once the answer is written.
func (h *Handlers) DownloadHoldExport(ctx context.Context, r api.DownloadHoldExportRequestObject) (api.DownloadHoldExportResponseObject, error) {
	e, body, err := h.exports.Download(ctx, uuid.UUID(r.HoldId), uuid.UUID(r.ExportId), r.Body.Reason)
	if err != nil {
		return nil, err
	}
	name := `attachment; filename="legal-hold-export-` + e.ID.String() + `.zip"`
	headers := api.DownloadHoldExport200ResponseHeaders{ContentDisposition: &name}
	return api.DownloadHoldExport200ApplicationzipResponse{Body: body, ContentLength: e.Size, Headers: headers}, nil
}

// GetHoldExportKey implements api.HoldsOperations.
func (h *Handlers) GetHoldExportKey(ctx context.Context, _ api.GetHoldExportKeyRequestObject) (api.GetHoldExportKeyResponseObject, error) {
	k, err := h.exports.Key(ctx)
	return api.GetHoldExportKey200JSONResponse{KeyId: k.ID, Algorithm: api.HoldExportKeyAlgorithm(k.Algorithm), PublicKey: k.Raw, Pem: k.PEM}, err
}

func exportOf(e export.Export) api.HoldExport {
	out := api.HoldExport{
		Id: types.UUID(e.ID), HoldId: types.UUID(e.HoldID), State: api.HoldExportState(e.State), RequestedAt: e.RequestedAt, RequestedBy: idPtr(e.RequestedBy),
		FinishedAt: timePtr(e.FinishedAt), Size: e.Size, Messages: e.Summary.Messages, Files: e.Summary.Files, Conversations: e.Summary.Conversations,
		DownloadedBy: idPtr(e.DownloadedBy), DownloadedAt: timePtr(e.DownloadedAt),
	}
	if e.Failure != "" {
		f := api.HoldExportFailure(e.Failure)
		out.Failure = &f
	}
	if e.SHA256 != "" {
		out.Sha256 = &e.SHA256
	}
	if e.KeyID != "" {
		out.KeyId = &e.KeyID
	}
	return out
}
