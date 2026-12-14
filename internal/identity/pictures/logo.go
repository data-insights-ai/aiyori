// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"time"

	"golang.org/x/image/draw"

	"github.com/data-insights-ai/aiyori/internal/audit"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Logo is the workspace's logo, a PNG the service encoded.
type Logo struct {
	PNG       []byte
	UpdatedAt time.Time
}

// The bounds of a logo: an upload of at most MaxLogoUpload bytes, decoded
// as avatars are (decodeImage: at most maxAvatarSide pixels a side, within
// avatarDecodeMemory) and stored at most logoSide pixels a side, enough
// for the installed app's largest icon (appicons.go).
const (
	MaxLogoUpload = 5 << 20
	logoSide      = 512
)

// SetWorkspaceLogo replaces the logo with the image in r; only admins may.
// Only PNG, JPEG, GIF and WebP decode (the type comes from the bytes, so
// SVG and anything scriptable is refused). The image is scaled to fit
// logoSide and stored as a new PNG: nothing of the upload but its pixels
// is kept, the same rule that makes attachments safe to show inline.
func (s *Service) SetWorkspaceLogo(ctx context.Context, r io.Reader) (identity.Workspace, error) {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return identity.Workspace{}, err
	}
	encoded, err := s.decodeLogo(ctx, p, r)
	if err != nil {
		return identity.Workspace{}, err
	}
	if err := s.setLogo(ctx, Logo{PNG: encoded, UpdatedAt: s.kernel.Now()}); err != nil {
		return identity.Workspace{}, fmt.Errorf("store the logo: %w", err)
	}
	s.kernel.Record(ctx, p, audit.WorkspaceLogoSet, identity.WorkspaceTarget, nil)
	return s.core.Workspace(ctx)
}

// DeleteWorkspaceLogo removes the logo; only admins may.
func (s *Service) DeleteWorkspaceLogo(ctx context.Context) error {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	if err := s.setLogo(ctx, Logo{}); err != nil {
		return fmt.Errorf("remove the logo: %w", err)
	}
	s.kernel.Record(ctx, p, audit.WorkspaceLogoDeleted, identity.WorkspaceTarget, nil)
	return nil
}

// setLogo stores the logo, or removes it, and tells every open page
// (identity.WorkspaceUpdated) in the same transaction.
func (s *Service) setLogo(ctx context.Context, l Logo) error {
	return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.SetWorkspaceLogo(ctx, l); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.WorkspaceEvent())
	})
}

// WorkspaceLogo returns the logo for everyone, as the sign-in page shows
// it; identity.ErrNotFound when there is none.
func (s *Service) WorkspaceLogo(ctx context.Context) (Logo, error) {
	return s.store.WorkspaceLogo(ctx)
}

// decodeLogo reads the upload, then decodes it in one of the avatars'
// slots: logos and avatars share the bound on images decoded at once.
func (s *Service) decodeLogo(ctx context.Context, p identity.Principal, r io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxLogoUpload+1))
	if err != nil {
		return nil, fmt.Errorf("read the logo: %w", err)
	}
	if len(raw) > MaxLogoUpload {
		return nil, fmt.Errorf("%w: logo: at most %d MiB", identity.ErrInvalidInput, MaxLogoUpload>>20)
	}
	release, err := s.uploads.Acquire(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	defer release()
	return logoPNG(raw)
}

// imageType names the raster type of data by its first bytes, "" for
// any other.
func imageType(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return "image/gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// logoPNG decodes an image, its type taken from its bytes, and encodes it
// again as a PNG that fits logoSide.
func logoPNG(raw []byte) ([]byte, error) {
	img, err := decodeImage(raw, imageType(raw))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, fit(img, logoSide)); err != nil {
		return nil, fmt.Errorf("encode the logo: %w", err)
	}
	return out.Bytes(), nil
}

// fit scales img down to at most side pixels a side, keeping its aspect;
// a smaller image keeps its size.
func fit(img image.Image, side int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > side || h > side {
		if w >= h {
			w, h = side, max(1, h*side/w)
		} else {
			w, h = max(1, w*side/h), side
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}
