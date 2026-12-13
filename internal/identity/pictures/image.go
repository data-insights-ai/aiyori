// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// maxAvatarSide bounds the width and the height of an uploaded image. The
// decoders hold several bytes per pixel, most for a progressive CMYK JPEG
// (4 components of coefficients) and a 16-bit interlaced PNG; at 2048
// pixels decoding and resizing one allocates at most avatarDecodeMemory
// (TestDecodingTheWorstImagesStaysInItsBudget measures it).
const maxAvatarSide = 2048

// avatarDecodeMemory is what decoding one avatar of maxAvatarSide may
// allocate in the worst case.
const avatarDecodeMemory = 128 << 20

// codec decodes one raster type; the type comes from the bytes.
type codec struct {
	config func(io.Reader) (image.Config, error)
	decode func(io.Reader) (image.Image, error)
}

// codecs are the raster types an avatar may come in. SVG is not among
// them: it is a document that can carry script.
var codecs = map[string]codec{
	"image/png":  {png.DecodeConfig, png.Decode},
	"image/jpeg": {jpeg.DecodeConfig, jpeg.Decode},
	"image/gif":  {gif.DecodeConfig, gif.Decode}, // the first frame
	"image/webp": {webp.DecodeConfig, webp.Decode},
}

// renderAvatar decodes an image, cuts the centered square, turns it as its
// EXIF orientation says and returns it as PNG in each of identity.AvatarSizes.
// Re-encoding keeps the pixels only, no metadata.
func renderAvatar(data []byte, contentType string) (map[int][]byte, error) {
	src, err := decodeImage(data, contentType)
	if err != nil {
		return nil, err
	}
	largest := identity.AvatarSizes[len(identity.AvatarSizes)-1]
	big := scale(src, centerSquare(src.Bounds()), largest)
	if contentType == "image/jpeg" {
		big = orient(big, jpegOrientation(data))
	}
	out := make(map[int][]byte, len(identity.AvatarSizes))
	for _, size := range identity.AvatarSizes {
		img := big
		if size != largest {
			img = scale(big, big.Bounds(), size)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, fmt.Errorf("encode the avatar: %w", err)
		}
		out[size] = buf.Bytes()
	}
	return out, nil
}

// decodeImage decodes an avatar or the workspace's logo within the
// budget: a raster type of codecs, at most maxAvatarSide pixels a side as
// its header says, and a decoder's panic refused like an unreadable image.
func decodeImage(data []byte, contentType string) (image.Image, error) {
	c, ok := codecs[contentType]
	if !ok {
		return nil, fmt.Errorf("%w: image: PNG, JPEG, GIF or WebP only", identity.ErrInvalidInput)
	}
	cfg, err := guarded(c.config, data)
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, fmt.Errorf("%w: image: cannot be read", identity.ErrInvalidInput)
	}
	if cfg.Width > maxAvatarSide || cfg.Height > maxAvatarSide {
		return nil, fmt.Errorf("%w: image: at most %d pixels wide and high", identity.ErrInvalidInput, maxAvatarSide)
	}
	src, err := guarded(c.decode, data)
	if err != nil {
		return nil, fmt.Errorf("%w: image: cannot be read", identity.ErrInvalidInput)
	}
	return src, nil
}

// guarded runs a decoder on data and turns a panic, which a crafted file
// may cause in a decoder, into an error like any unreadable image.
func guarded[T any](decode func(io.Reader) (T, error), data []byte) (out T, err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("%w: image: cannot be read", identity.ErrInvalidInput)
		}
	}()
	return decode(bytes.NewReader(data))
}

// centerSquare is the largest square in the middle of r.
func centerSquare(r image.Rectangle) image.Rectangle {
	side := min(r.Dx(), r.Dy())
	x := r.Min.X + (r.Dx()-side)/2
	y := r.Min.Y + (r.Dy()-side)/2
	return image.Rect(x, y, x+side, y+side)
}

// scale draws the part of src in from onto a new square of side pixels.
func scale(src image.Image, from image.Rectangle, side int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, from, draw.Src, nil)
	return dst
}

// orient turns or mirrors a square as an EXIF orientation (1 to 8) says,
// so it shows upright. A centered square turns the same before and after
// cutting, so the cut square is turned.
func orient(img *image.RGBA, orientation int) *image.RGBA {
	from := sources[orientation]
	if from == nil {
		return img
	}
	n := img.Bounds().Dx() - 1
	out := image.NewRGBA(img.Bounds())
	for y := range n + 1 {
		for x := range n + 1 {
			sx, sy := from(x, y, n)
			out.SetRGBA(x, y, img.RGBAAt(sx, sy))
		}
	}
	return out
}

// sources map a pixel of the upright square to where it is stored, for
// each EXIF orientation other than 1; n is the last index.
var sources = map[int]func(x, y, n int) (int, int){
	2: func(x, y, n int) (int, int) { return n - x, y },
	3: func(x, y, n int) (int, int) { return n - x, n - y },
	4: func(x, y, n int) (int, int) { return x, n - y },
	5: func(x, y, _ int) (int, int) { return y, x },
	6: func(x, y, n int) (int, int) { return y, n - x },
	7: func(x, y, n int) (int, int) { return n - y, n - x },
	8: func(x, y, n int) (int, int) { return n - y, x },
}

// jpegOrientation reads the EXIF orientation of a JPEG, 1 (upright) when
// it has none. It walks the segments before the image data only.
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(data) && data[i] == 0xFF; {
		marker := data[i+1]
		end := i + 2 + int(binary.BigEndian.Uint16(data[i+2:]))
		if marker == 0xDA || end > len(data) || end < i+4 {
			return 1
		}
		if marker == 0xE1 {
			if o := exifOrientation(data[i+4 : end]); o != 0 {
				return o
			}
		}
		i = end
	}
	return 1
}

// exifOrientation finds tag 0x0112 in the first IFD of an APP1 segment;
// 0 when the segment is no EXIF or has no valid orientation.
func exifOrientation(segment []byte) int {
	tiff, ok := bytes.CutPrefix(segment, []byte("Exif\x00\x00"))
	if !ok || len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder = binary.BigEndian
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
	default:
		return 0
	}
	ifd := int64(order.Uint32(tiff[4:]))
	if ifd+2 > int64(len(tiff)) {
		return 0
	}
	entries := tiff[ifd+2:]
	for range order.Uint16(tiff[ifd:]) {
		if len(entries) < 12 {
			return 0
		}
		if order.Uint16(entries) == 0x0112 {
			if o := int(order.Uint16(entries[8:])); o >= 1 && o <= 8 {
				return o
			}
			return 0
		}
		entries = entries[12:]
	}
	return 0
}
