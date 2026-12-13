// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

var (
	red  = color.RGBA{R: 255, A: 255}
	blue = color.RGBA{B: 255, A: 255}
)

// halves is a w×h image, left half red and right half blue, or top and
// bottom when vertical.
func halves(w, h int, vertical bool) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := red
			if !vertical && x >= w/2 || vertical && y >= h/2 {
				c = blue
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withOrientation is a JPEG of img with an EXIF segment saying orientation.
func withOrientation(t *testing.T, img image.Image, orientation uint16) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	tiff = binary.BigEndian.AppendUint16(tiff, orientation)
	tiff = append(tiff, 0, 0, 0, 0, 0, 0)
	segment := append([]byte("Exif\x00\x00"), tiff...)
	app1 := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(segment)+2))
	data := buf.Bytes()
	return append(append(append([]byte{}, data[:2]...), append(app1, segment...)...), data[2:]...)
}

func readAvatar(t *testing.T, h *harness, token string, userID uuid.UUID, size int) image.Image {
	t.Helper()
	f, err := h.pictures.Avatar(h.As(token), userID, size, uuid.UUID{})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Body.Close() //nolint:errcheck // a read-only memory file
	data, err := io.ReadAll(f.Body)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("Exif")) {
		t.Error("the stored avatar kept its EXIF data")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestAnAvatarIsCutResizedAndVersioned(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	p, err := h.pictures.SetAvatar(h.As(bob.Token), pictures.AvatarUpload{ContentType: "image/png", Body: bytes.NewReader(encodePNG(t, halves(300, 200, false)))})
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasAvatar() {
		t.Fatal("no avatar version")
	}
	for _, size := range identity.AvatarSizes {
		img := readAvatar(t, h, ada.Token, bob.User.ID, size)
		if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
			t.Errorf("size %d is %v", size, b)
		}
	}
	known, err := h.pictures.Avatar(h.As(ada.Token), bob.User.ID, 64, p.Avatar)
	if err != nil || known.Body != nil {
		t.Errorf("a known version was opened again: %v", err)
	}
	if _, err := h.pictures.Avatar(h.As(ada.Token), bob.User.ID, 100, uuid.UUID{}); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an unknown size: %v", err)
	}
	if err := h.pictures.RemoveAvatar(h.As(bob.Token)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pictures.Avatar(h.As(ada.Token), bob.User.ID, 64, uuid.UUID{}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a removed avatar: %v", err)
	}
	if n := h.blobs.Len(); n != 0 {
		t.Errorf("%d files left after removal", n)
	}
	if n := len(changes(h)); n != 2 {
		t.Errorf("%d events, want one for setting and one for removing", n)
	}
}

func TestAnAvatarTurnsAsItsExifSays(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	// Stored with red on top; orientation 6 shows it turned clockwise, red on the right.
	data := withOrientation(t, halves(64, 64, true), 6)
	if _, err := h.pictures.SetAvatar(h.As(bob.Token), pictures.AvatarUpload{ContentType: "image/jpeg", Body: bytes.NewReader(data)}); err != nil {
		t.Fatal(err)
	}
	img := readAvatar(t, h, bob.Token, bob.User.ID, 256)
	right, _, _, _ := img.At(240, 128).RGBA()
	left, _, _, _ := img.At(16, 128).RGBA()
	if right < 0xc000 || left > 0x4000 {
		t.Errorf("not turned: red is %#x on the right, %#x on the left", right, left)
	}
}

func TestOnlyRasterImagesOfBoundedSizeBecomeAvatars(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	// One pixel past the largest side an avatar may have.
	wide, high := image.NewGray(image.Rect(0, 0, 2049, 1)), image.NewGray(image.Rect(0, 0, 1, 2049))
	cases := map[string]struct {
		upload pictures.AvatarUpload
		want   error
	}{
		"svg":           {pictures.AvatarUpload{ContentType: "text/xml; charset=utf-8", Body: bytes.NewReader([]byte("<svg/>"))}, identity.ErrInvalidInput},
		"broken":        {pictures.AvatarUpload{ContentType: "image/png", Body: bytes.NewReader([]byte("\x89PNG\r\n\x1a\nnot really"))}, identity.ErrInvalidInput},
		"png too wide":  {pictures.AvatarUpload{ContentType: "image/png", Body: bytes.NewReader(encodePNG(t, wide))}, identity.ErrInvalidInput},
		"jpeg too high": {pictures.AvatarUpload{ContentType: "image/jpeg", Body: bytes.NewReader(encoded(t, jpegOf, high))}, identity.ErrInvalidInput},
		"gif too wide":  {pictures.AvatarUpload{ContentType: "image/gif", Body: bytes.NewReader(encoded(t, gifOf, wide))}, identity.ErrInvalidInput},
		"webp too wide": {pictures.AvatarUpload{ContentType: "image/webp", Body: bytes.NewReader(fixture(t, "too-wide.webp"))}, identity.ErrInvalidInput},
		"too large":     {pictures.AvatarUpload{ContentType: "image/png", Body: io.LimitReader(zeros{}, pictures.MaxAvatarSize+1)}, identity.ErrTooLarge},
	}
	for name, c := range cases {
		if _, err := h.pictures.SetAvatar(h.As(bob.Token), c.upload); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if p, _ := h.People.Profile(h.As(bob.Token), bob.User.ID); p.HasAvatar() {
		t.Error("a refused image became the avatar")
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func jpegOf(w io.Writer, img image.Image) error { return jpeg.Encode(w, img, nil) }
func gifOf(w io.Writer, img image.Image) error  { return gif.Encode(w, img, nil) }

func encoded(t *testing.T, encode func(io.Writer, image.Image) error, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// animated is a GIF whose first frame is red on the left and blue on the
// right and whose second is green all over.
func animated(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{red, blue, color.RGBA{G: 255, A: 255}}
	first := image.NewPaletted(image.Rect(0, 0, 64, 64), palette)
	second := image.NewPaletted(first.Rect, palette)
	for y := range 64 {
		for x := range 64 {
			first.SetColorIndex(x, y, uint8(x/32))
			second.SetColorIndex(x, y, 2)
		}
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Each raster type comes out red on the left and blue on the right as it
// went in: a GIF's first frame, WebP, and a CMYK JPEG in RGB.
func TestEveryRasterTypeBecomesAnAvatar(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	for name, upload := range map[string]pictures.AvatarUpload{
		"animated gif": {ContentType: "image/gif", Body: bytes.NewReader(animated(t))},
		"webp":         {ContentType: "image/webp", Body: bytes.NewReader(fixture(t, "halves.webp"))},
		"cmyk jpeg":    {ContentType: "image/jpeg", Body: bytes.NewReader(fixture(t, "halves-cmyk.jpg"))},
	} {
		if _, err := h.pictures.SetAvatar(h.As(bob.Token), upload); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		img := readAvatar(t, h, bob.Token, bob.User.ID, 256)
		lr, _, lb, _ := img.At(16, 128).RGBA()
		rr, _, rb, _ := img.At(240, 128).RGBA()
		if lr < 0xc000 || lb > 0x4000 || rb < 0xc000 || rr > 0x4000 {
			t.Errorf("%s: left %#x/%#x, right %#x/%#x (red/blue)", name, lr, lb, rr, rb)
		}
	}
}

// An import gives an account an avatar only while it has none.
func TestAnImportSetsAnAvatarOnlyWhereThereIsNone(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin().User
	upload := func() pictures.AvatarUpload {
		return pictures.AvatarUpload{ContentType: "image/png", Body: bytes.NewReader(encodePNG(t, halves(64, 64, false)))}
	}
	if err := h.pictures.ImportAvatar(t.Context(), ada.ID, upload()); err != nil {
		t.Fatal(err)
	}
	first, err := h.Store.ProfileOf(t.Context(), ada.ID)
	if err != nil || !first.HasAvatar() {
		t.Fatalf("the imported avatar: %+v %v", first, err)
	}
	if err := h.pictures.ImportAvatar(t.Context(), ada.ID, upload()); err != nil {
		t.Fatal(err)
	}
	if again, _ := h.Store.ProfileOf(t.Context(), ada.ID); again.Avatar != first.Avatar {
		t.Error("an import again replaced the avatar")
	}
	bad := pictures.AvatarUpload{ContentType: "text/plain", Body: bytes.NewReader([]byte("x"))}
	if err := h.pictures.ImportAvatar(t.Context(), uuid.NewV7(), bad); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("a file that is no image: %v", err)
	}
}
