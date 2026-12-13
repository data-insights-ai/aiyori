// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{R: 255, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// bomb is a PNG whose header claims 30000 by 30000 pixels: a few bytes
// that would take gigabytes to decode.
func bomb() []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 30000)
	binary.BigEndian.PutUint32(ihdr[4:], 30000)
	ihdr[8], ihdr[9] = 8, 6 // 8 bits, RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	_ = binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

func TestAnUploadedImageGetsAThumbnailThatFitsTheSide(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a, err := h.service.Upload(ada, c.ID, chat.Upload{Name: "wide.png", ContentType: "image/png", Body: bytes.NewReader(pngOf(t, 1200, 600))})
	if err != nil || a.Thumbnail != (chat.Size{Width: 480, Height: 240}) {
		t.Fatalf("upload: %+v, %v", a.Thumbnail, err)
	}
	stored, _ := h.Store.AttachmentByID(ada, a.ID)
	if stored.Thumbnail != a.Thumbnail {
		t.Errorf("stored size: %+v", stored.Thumbnail)
	}
	got, body, err := h.service.Thumbnail(ada, a.ID)
	if err != nil || got.ThumbnailType() != "image/png" {
		t.Fatalf("thumbnail: %+v, %v", got, err)
	}
	img, format, err := image.Decode(bytes.NewReader([]byte(read(t, body))))
	if err != nil || format != "png" || img.Bounds().Dx() != 480 || img.Bounds().Dy() != 240 {
		t.Errorf("thumbnail image: %s %v, %v", format, img.Bounds(), err)
	}
	// Whoever cannot download the file cannot see its thumbnail either.
	private := h.Channel(ada, "private", chat.KindPrivate)
	hidden, _ := h.service.Upload(ada, private.ID, chat.Upload{Name: "p.png", ContentType: "image/png", Body: bytes.NewReader(pngOf(t, 10, 10))})
	bob, _ := h.Member()
	if _, _, err := h.service.Thumbnail(bob, hidden.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider reads a thumbnail: %v", err)
	}
}

func TestASmallJPEGKeepsItsSizeAndType(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a, err := h.service.Upload(ada, c.ID, chat.Upload{Name: "photo.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(jpegOf(t, 300, 200))})
	if err != nil || a.Thumbnail != (chat.Size{Width: 300, Height: 200}) || a.ThumbnailType() != "image/jpeg" {
		t.Fatalf("upload: %+v, %v", a, err)
	}
	_, body, err := h.service.Thumbnail(ada, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, format, err := image.DecodeConfig(bytes.NewReader([]byte(read(t, body)))); err != nil || format != "jpeg" {
		t.Errorf("thumbnail: %s, %v", format, err)
	}
}

func TestFilesThatAreNoImageOrTooLargeGetNoThumbnail(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	text := h.Upload(ada, c.ID, "notes.txt", "hello")
	large, err := h.service.Upload(ada, c.ID, chat.Upload{Name: "bomb.png", ContentType: "image/png", Body: bytes.NewReader(bomb())})
	if err != nil {
		t.Fatalf("an image without a thumbnail still uploads: %v", err)
	}
	for _, a := range []chat.Attachment{text, large} {
		if a.HasThumbnail() {
			t.Errorf("%s has a thumbnail: %+v", a.Name, a.Thumbnail)
		}
		if _, _, err := h.service.Thumbnail(ada, a.ID); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("%s: %v", a.Name, err)
		}
	}
}

func TestAPurgedImageTakesItsThumbnailAlong(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a, _ := h.service.Upload(ada, c.ID, chat.Upload{Name: "a.png", ContentType: "image/png", Body: bytes.NewReader(pngOf(t, 20, 20))})
	if h.Blobs.Len() != 2 {
		t.Fatalf("%d blobs, want the image and its thumbnail", h.Blobs.Len())
	}
	if err := h.service.DeleteUpload(ada, a.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := h.service.PurgeAttachments(ada, time.Hour); err != nil || n != 1 {
		t.Fatalf("purge: %d, %v", n, err)
	}
	if h.Blobs.Len() != 0 {
		t.Errorf("%d blobs left", h.Blobs.Len())
	}
}

// noSizes is a store that cannot record a thumbnail's size.
type noSizes struct{ *chattest.Store }

func (noSizes) SetAttachmentThumbnail(context.Context, uuid.UUID, chat.Size) error {
	return errors.New("the database is gone")
}

func TestAThumbnailWhoseSizeIsNotRecordedIsNotKept(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	service := files.New(h.Service, noSizes{h.Store})
	a, err := service.Upload(ada, c.ID, chat.Upload{Name: "a.png", ContentType: "image/png", Body: bytes.NewReader(pngOf(t, 20, 20))})
	if err != nil || a.HasThumbnail() {
		t.Fatalf("upload: %+v, %v", a.Thumbnail, err)
	}
	if h.Blobs.Len() != 1 {
		t.Errorf("%d blobs, want the image alone", h.Blobs.Len())
	}
}

func TestThePurgeDeletesAnImagesThumbnailEvenWhenNoRowNamesIt(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	// Images without a recorded thumbnail: one with a stray thumbnail
	// blob, one with none at all, which the purge takes as deleted.
	stray, _ := h.service.Upload(ada, c.ID, chat.Upload{Name: "stray.png", ContentType: "image/png", Body: bytes.NewReader(bomb())})
	plain, _ := h.service.Upload(ada, c.ID, chat.Upload{Name: "plain.png", ContentType: "image/png", Body: bytes.NewReader(bomb())})
	if err := h.Blobs.Put(ada, stray.ThumbnailKey(), bytes.NewReader([]byte("thumb")), storage.ObjectMeta{ContentType: "image/png"}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []chat.Attachment{stray, plain} {
		if err := h.service.DeleteUpload(ada, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := h.service.PurgeAttachments(ada, time.Hour); err != nil || n != 2 {
		t.Fatalf("purge: %d, %v", n, err)
	}
	if h.Blobs.Len() != 0 {
		t.Errorf("%d blobs left", h.Blobs.Len())
	}
}
