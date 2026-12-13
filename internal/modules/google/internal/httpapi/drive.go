// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive"
)

// GetDriveConnection implements api.StrictServerInterface.
func (h *Handlers) GetDriveConnection(ctx context.Context, _ api.GetDriveConnectionRequestObject) (api.GetDriveConnectionResponseObject, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	ok, err := h.drive.Connected(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	return api.GetDriveConnection200JSONResponse{Connected: ok}, nil
}

// SearchDriveFiles implements api.StrictServerInterface.
func (h *Handlers) SearchDriveFiles(ctx context.Context, r api.SearchDriveFilesRequestObject) (api.SearchDriveFilesResponseObject, error) {
	found, err := h.drive.Search(ctx, maybe.Value(r.Params.Account), maybe.Value(r.Params.Q))
	if err != nil {
		return nil, err
	}
	return api.SearchDriveFiles200JSONResponse{Account: found.Account, Items: mapped(found.Files, toDriveFile)}, nil
}

// GetDriveFile implements api.StrictServerInterface.
func (h *Handlers) GetDriveFile(ctx context.Context, r api.GetDriveFileRequestObject) (api.GetDriveFileResponseObject, error) {
	f, err := h.drive.File(ctx, r.FileId)
	if err != nil {
		return nil, err
	}
	return api.GetDriveFile200JSONResponse(toDriveFile(f)), nil
}

// ReadDriveFile implements api.StrictServerInterface.
func (h *Handlers) ReadDriveFile(ctx context.Context, r api.ReadDriveFileRequestObject) (api.ReadDriveFileResponseObject, error) {
	f, err := h.drive.Read(ctx, maybe.Value(r.Params.Account), r.FileId)
	if err != nil {
		return nil, err
	}
	return api.ReadDriveFile200JSONResponse{Account: f.Account, File: toDriveFile(f.DriveFile), Text: f.Text, Cut: f.Cut}, nil
}

func toDriveFile(f google.DriveFile) api.DriveFile {
	return api.DriveFile{
		Id: f.ID, Name: f.Name, MimeType: f.MimeType, Link: f.Link, IconLink: maybe.Of(f.Icon), Owner: maybe.Of(f.Owner),
		ModifiedAt: f.Modified.UTC(), SharedDrive: f.Shared,
	}
}

// CreateDriveFile implements api.StrictServerInterface.
func (h *Handlers) CreateDriveFile(ctx context.Context, r api.CreateDriveFileRequestObject) (api.CreateDriveFileResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	f := google.NewDriveFile{
		Name: r.Body.Name, Kind: google.DriveKind(r.Body.Kind), Text: maybe.Value(r.Body.Text),
		ParentID: maybe.Value(r.Body.ParentId), Formulas: maybe.Value(r.Body.Formulas),
	}
	out, err := h.drive.CreateFile(ctx, w, drive.NewFile{Account: maybe.Value(r.Body.Account), NewDriveFile: f})
	if err != nil {
		return nil, err
	}
	return api.CreateDriveFile201JSONResponse{Account: out.Account, File: toDriveFile(out.File)}, nil
}

// UpdateDriveFile implements api.StrictServerInterface.
func (h *Handlers) UpdateDriveFile(ctx context.Context, r api.UpdateDriveFileRequestObject) (api.UpdateDriveFileResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	out, err := h.drive.UpdateFile(ctx, w, drive.FileChange{Account: maybe.Value(r.Body.Account), FileID: r.FileId,
		Name: r.Body.Name, ParentID: maybe.Value(r.Body.ParentId), Text: r.Body.Text,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateDriveFile200JSONResponse{Account: out.Account, File: toDriveFile(out.File)}, nil
}
