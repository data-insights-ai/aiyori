// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"uuid"

	// The decoders image.Decode reads an upload with: GIF (its first
	// frame) and WebP beside JPEG and PNG, the types a browser shows inline.
	_ "image/gif"

	"github.com/bds421/rho-kit/infra/v2/storage"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// ThumbnailSide is the longer side of a thumbnail at most, in pixels, as
// the api states it (AttachmentThumbnail): what a list of messages shows
// of an image, instead of loading the original.
const ThumbnailSide = 480

// maxThumbnailPixels bounds the images a thumbnail is made of, for the
// time scaling takes; 40 million pixels is more than a phone's photo has.
// What a decode may hold is bounded apart (thumbnailBudget), so a small
// file that claims a huge size (a decompression bomb) gets no thumbnail.
const maxThumbnailPixels = 40_000_000

// thumbnailing bounds the thumbnails made at once, each of which holds a
// decoded image, whatever the uploads open at once.
const thumbnailing = 2

// thumbnail makes and stores the small copy of an uploaded image and
// returns its size; zero for every other file. It never fails the upload:
// an image it cannot read keeps no thumbnail, and the page shows the
// original as for a file from before.
func (s *Service) thumbnail(ctx context.Context, att chat.Attachment) chat.Size {
	if !att.Inline() {
		return chat.Size{}
	}
	select {
	case s.thumbs <- struct{}{}:
		defer func() { <-s.thumbs }()
	case <-ctx.Done():
		return chat.Size{}
	}
	size, err := s.storeThumbnail(ctx, att)
	if err != nil {
		s.k.Logger().WarnContext(ctx, "no thumbnail for an image", slog.String("attachment", att.ID.String()), slog.Any("error", err))
		return chat.Size{}
	}
	return size
}

func (s *Service) storeThumbnail(ctx context.Context, att chat.Attachment) (chat.Size, error) {
	original, _, err := s.k.Blobs().Get(ctx, att.BlobKey())
	if err != nil {
		return chat.Size{}, fmt.Errorf("read the image: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(original, att.Size))
	_ = original.Close() // read to its end, or failed already
	if err != nil {
		return chat.Size{}, fmt.Errorf("read the image: %w", err)
	}
	small, err := scaledImage(data, att.ThumbnailType())
	if err != nil {
		return chat.Size{}, err
	}
	b := small.img.Bounds()
	if err := s.k.Blobs().Put(ctx, att.ThumbnailKey(), bytes.NewReader(small.encoded), storage.ObjectMeta{ContentType: att.ThumbnailType()}); err != nil {
		return chat.Size{}, fmt.Errorf("store the thumbnail: %w", err)
	}
	size := chat.Size{Width: b.Dx(), Height: b.Dy()}
	if err := s.store.SetAttachmentThumbnail(ctx, att.ID, size); err != nil {
		// No row names it: the purge still tries it with the file, but
		// nothing should wait for that.
		if derr := s.k.Blobs().Delete(ctx, att.ThumbnailKey()); derr != nil && !errors.Is(derr, storage.ErrObjectNotFound) {
			err = errors.Join(err, fmt.Errorf("delete the thumbnail: %w", derr))
		}
		return chat.Size{}, err
	}
	return size, nil
}

// scaled is a thumbnail, as an image and encoded.
type scaled struct {
	img     image.Image
	encoded []byte
}

var errTooManyPixels = errors.New("the image has too many pixels")

// scaledImage decodes an image and scales it to fit ThumbnailSide on both
// sides, keeping its aspect; one that fits already keeps its size. It
// encodes the result as contentType (JPEG or PNG).
func scaledImage(data []byte, contentType string) (scaled, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return scaled{}, fmt.Errorf("read the image's size: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width*config.Height > maxThumbnailPixels ||
		decodeCost(data, config, format) > thumbnailBudget {
		return scaled{}, errTooManyPixels
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return scaled{}, fmt.Errorf("decode the image: %w", err)
	}
	w, h := fit(src.Bounds().Dx(), src.Bounds().Dy())
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var out bytes.Buffer
	if contentType == "image/jpeg" {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82})
	} else {
		err = png.Encode(&out, dst)
	}
	if err != nil {
		return scaled{}, fmt.Errorf("encode the thumbnail: %w", err)
	}
	return scaled{img: dst, encoded: out.Bytes()}, nil
}

// fit scales a width and height to ThumbnailSide on the longer side, never
// up, and never below one pixel.
func fit(w, h int) (int, int) {
	longer := max(w, h)
	if longer <= ThumbnailSide {
		return w, h
	}
	return max(1, (w*ThumbnailSide+longer/2)/longer), max(1, (h*ThumbnailSide+longer/2)/longer)
}

// Thumbnail opens an image's thumbnail for the caller, who may read it as
// they may download the file (Download); ErrNotFound for a file without
// one. The caller closes the reader, which frees its download slot.
func (s *Service) Thumbnail(ctx context.Context, id uuid.UUID) (chat.Attachment, io.ReadCloser, error) {
	att, a, err := s.attachment(ctx, id)
	if err != nil {
		return chat.Attachment{}, nil, err
	}
	// A thumbnail is made once the scanner found the image clean, but it
	// is served by the file's state, as the file is (finishScan).
	if err := downloadable(att); err != nil {
		return chat.Attachment{}, nil, err
	}
	if !att.HasThumbnail() {
		return chat.Attachment{}, nil, fmt.Errorf("%w: the file has no thumbnail", chat.ErrNotFound)
	}
	body, err := s.OpenBlob(ctx, a.Caller.UserID, att.ThumbnailKey())
	if err != nil {
		return chat.Attachment{}, nil, err
	}
	return att, body, nil
}
