// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bufio"
	"context"
	"mime"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// sniffLen is what HTTP's content sniffing reads (WHATWG MIME Sniffing).
const sniffLen = 512

// downloadPolicy keeps a downloaded file from running anything, should a
// browser render it after all.
const downloadPolicy = "default-src 'none'; sandbox"

// UploadAttachment implements api.StrictServerInterface. The type comes
// from the first bytes, never from the client's Content-Type.
func (h *Handlers) UploadAttachment(ctx context.Context, r api.UploadAttachmentRequestObject) (api.UploadAttachmentResponseObject, error) {
	body := bufio.NewReaderSize(r.Body, sniffLen)
	head, _ := body.Peek(sniffLen) // a shorter file is all head; a read error surfaces in the upload
	a, err := h.parts.Files.Upload(ctx, uuid.UUID(r.ChannelId), chat.Upload{
		Name: r.Params.Name, ContentType: http.DetectContentType(head), Body: body,
	})
	if err != nil {
		return nil, err
	}
	return api.UploadAttachment201JSONResponse(toAttachment(a)), nil
}

// GetAttachment implements api.StrictServerInterface.
func (h *Handlers) GetAttachment(ctx context.Context, r api.GetAttachmentRequestObject) (api.GetAttachmentResponseObject, error) {
	a, err := h.parts.Files.Attachment(ctx, uuid.UUID(r.AttachmentId))
	if err != nil {
		return nil, err
	}
	return api.GetAttachment200JSONResponse(toAttachment(a)), nil
}

// DeleteAttachment implements api.StrictServerInterface.
func (h *Handlers) DeleteAttachment(ctx context.Context, r api.DeleteAttachmentRequestObject) (api.DeleteAttachmentResponseObject, error) {
	if err := h.parts.Files.DeleteUpload(ctx, uuid.UUID(r.AttachmentId)); err != nil {
		return nil, err
	}
	return api.DeleteAttachment204Response{}, nil
}

// GetAttachmentContent implements api.StrictServerInterface. Only the
// image types a browser shows safely come inline; everything else is a
// download, and nothing is sniffed again.
func (h *Handlers) GetAttachmentContent(ctx context.Context, r api.GetAttachmentContentRequestObject) (api.GetAttachmentContentResponseObject, error) {
	a, body, err := h.parts.Files.Download(ctx, uuid.UUID(r.AttachmentId))
	if err != nil {
		return nil, err
	}
	disposition := "attachment"
	if a.Inline() {
		disposition = "inline"
	}
	// FormatMediaType gives "" for a name it cannot encode; the browser then
	// picks a name itself.
	if named := mime.FormatMediaType(disposition, map[string]string{"filename": a.Name}); named != "" {
		disposition = named
	}
	return api.GetAttachmentContent200AsteriskResponse{
		Body: body, ContentType: a.ContentType, ContentLength: a.Size,
		Headers: api.GetAttachmentContent200ResponseHeaders{
			ContentDisposition:    disposition,
			XContentTypeOptions:   "nosniff",
			ContentSecurityPolicy: downloadPolicy,
			// Readers can lose access, so no shared cache keeps a copy.
			CacheControl: "private, max-age=300",
		},
	}, nil
}

// GetAttachmentThumbnail implements api.StrictServerInterface: the image's
// small copy, which the server made itself, inline.
func (h *Handlers) GetAttachmentThumbnail(ctx context.Context, r api.GetAttachmentThumbnailRequestObject) (api.GetAttachmentThumbnailResponseObject, error) {
	a, body, err := h.parts.Files.Thumbnail(ctx, uuid.UUID(r.AttachmentId))
	if err != nil {
		return nil, err
	}
	headers := api.GetAttachmentThumbnail200ResponseHeaders{
		XContentTypeOptions: "nosniff", ContentSecurityPolicy: downloadPolicy,
		// Readers can lose access, so a copy lives as briefly as the file's.
		CacheControl: "private, max-age=300",
	}
	if a.ThumbnailType() == "image/jpeg" {
		return api.GetAttachmentThumbnail200ImagejpegResponse{Body: body, Headers: headers}, nil
	}
	return api.GetAttachmentThumbnail200ImagepngResponse{Body: body, Headers: headers}, nil
}

func toAttachment(a chat.Attachment) api.Attachment {
	out := api.Attachment{
		Id: types.UUID(a.ID), ChannelId: types.UUID(a.ChannelID), Name: a.Name, ContentType: a.ContentType,
		Size: a.Size, State: api.AttachmentState(a.State), Inline: a.Inline(), CreatedAt: a.CreatedAt,
	}
	if a.Attached() {
		out.MessageId = new(types.UUID(a.MessageID))
	}
	if a.HasThumbnail() {
		out.Thumbnail = &api.AttachmentThumbnail{Width: a.Thumbnail.Width, Height: a.Thumbnail.Height}
	}
	if a.Scan != chat.ScanNone {
		out.Scan = new(api.AttachmentScan(a.Scan))
	}
	if a.Threat != "" {
		out.Threat = new(a.Threat)
	}
	return out
}

func attachmentIDs(in *api.AttachmentIds) []uuid.UUID {
	if in == nil {
		return nil
	}
	return ids(*in)
}
