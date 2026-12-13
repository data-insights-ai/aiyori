// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emoji

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/gif"
	"image/png"
	"io"

	"golang.org/x/image/webp"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// MaxSize bounds a custom emoji's image; maxEmojiSide its width and
// height, so decoding one frame allocates at most a megabyte.
const (
	MaxSize      = 256 << 10
	maxEmojiSide = 512
)

// emojiCodecs are the types a custom emoji may come in, by its bytes.
// SVG is none: it is a document that can carry script.
var emojiCodecs = map[string]codec{
	"image/png":  {png.DecodeConfig, png.Decode},
	"image/gif":  {gif.DecodeConfig, gif.Decode}, // the first frame
	"image/webp": {webp.DecodeConfig, webp.Decode},
}

// codec decodes one raster type.
type codec struct {
	config func(io.Reader) (image.Config, error)
	decode func(io.Reader) (image.Image, error)
}

// emojiImage is a checked custom emoji: its type from its bytes, whether
// it moves, and for one that does the PNG of its first frame.
type emojiImage struct {
	contentType string
	animated    bool
	still       []byte
}

// checkEmojiImage accepts a square PNG, GIF or WebP of at most
// maxEmojiSide pixels whose first frame decodes as contentType, the type
// the HTTP adapter detected from the bytes. An animated WebP is refused,
// as Go's decoder reads none: GIF is the animated format.
func checkEmojiImage(data []byte, contentType string) (emojiImage, error) {
	c, ok := emojiCodecs[contentType]
	if !ok {
		return emojiImage{}, fmt.Errorf("%w: image: PNG, GIF or WebP only", chat.ErrInvalidInput)
	}
	cfg, err := c.config(bytes.NewReader(data))
	if err != nil {
		return emojiImage{}, fmt.Errorf("%w: image: unreadable", chat.ErrInvalidInput)
	}
	if cfg.Width != cfg.Height || cfg.Width < 1 || cfg.Width > maxEmojiSide {
		return emojiImage{}, fmt.Errorf("%w: image: square, at most %d pixels a side", chat.ErrInvalidInput, maxEmojiSide)
	}
	first, err := decodeFrame(c, data)
	if err != nil {
		return emojiImage{}, fmt.Errorf("%w: image: unreadable (an animated image must be a GIF)", chat.ErrInvalidInput)
	}
	out := emojiImage{contentType: contentType, animated: animated(contentType, data)}
	if out.animated {
		var buf bytes.Buffer
		if err := png.Encode(&buf, first); err != nil {
			return emojiImage{}, fmt.Errorf("encode the still: %w", err)
		}
		out.still = buf.Bytes()
	}
	return out, nil
}

// decodeFrame decodes the first frame; a decoder's panic on a crafted
// file is an unreadable image.
func decodeFrame(c codec, data []byte) (img image.Image, err error) {
	defer func() {
		if r := recover(); r != nil {
			img, err = nil, fmt.Errorf("decode: %v", r)
		}
	}()
	return c.decode(bytes.NewReader(data))
}

// animated reports whether a GIF has more than one frame or a PNG is an
// APNG (an acTL chunk), which browsers both play.
func animated(contentType string, data []byte) bool {
	switch contentType {
	case "image/gif":
		return gifFrames(data) > 1
	case "image/png":
		return hasPNGChunk(data, "acTL")
	}
	return false
}

// gifFrames counts a GIF's image descriptors by walking its blocks,
// without decoding a pixel; a malformed file counts what it reached.
func gifFrames(data []byte) int {
	const header = 13 // signature, version and the logical screen descriptor
	if len(data) < header {
		return 0
	}
	i := header + colorTable(data[10])
	frames := 0
	for i < len(data) {
		switch data[i] {
		case 0x21: // an extension: label, then sub-blocks
			i = skipSubBlocks(data, i+2)
		case 0x2c: // an image: descriptor, local table, LZW code size, sub-blocks
			frames++
			if i+10 > len(data) {
				return frames
			}
			i = skipSubBlocks(data, i+10+colorTable(data[i+9])+1)
		default: // the trailer, or something broken
			return frames
		}
	}
	return frames
}

// colorTable is the size of the color table a packed field announces.
func colorTable(packed byte) int {
	if packed&0x80 == 0 {
		return 0
	}
	return 3 << ((packed & 0x07) + 1)
}

// skipSubBlocks returns the index after the sub-blocks starting at i.
func skipSubBlocks(data []byte, i int) int {
	for i < len(data) {
		n := int(data[i])
		i += 1 + n
		if n == 0 {
			return i
		}
	}
	return len(data)
}

// hasPNGChunk reports whether a chunk of this type comes before the image
// data.
func hasPNGChunk(data []byte, kind string) bool {
	for i := 8; i+8 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[i:]))
		switch string(data[i+4 : i+8]) {
		case kind:
			return true
		case "IDAT", "IEND":
			return false
		}
		if n < 0 || n > len(data) {
			return false
		}
		i += 12 + n
	}
	return false
}
