// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emoji

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/png"
	"io"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// squarePNG is a 4×4 PNG.
func squarePNG(t testing.TB) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{G: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// pngChunk encodes one chunk with its length and CRC.
func pngChunk(kind string, body []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	out = append(out, kind...)
	out = append(out, body...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(append([]byte(kind), body...)))
}

// withChunk inserts a chunk before the first chunk of type before.
func withChunk(t testing.TB, data []byte, before string, chunk []byte) []byte {
	t.Helper()
	at := bytes.Index(data, []byte(before)) - 4
	if at < 8 {
		t.Fatalf("no %s chunk", before)
	}
	return append(append(append([]byte{}, data[:at]...), chunk...), data[at:]...)
}

// acTL announces one frame played forever.
var acTL = pngChunk("acTL", []byte{0, 0, 0, 1, 0, 0, 0, 0})

// stillWebP is a 1×1 lossless WebP.
var stillWebP = []byte("RIFF\x1a\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00\x2f\x00\x00\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07\x00")

// animatedWebP is a 1×1 canvas whose VP8X flags animation, with an ANIM
// chunk and no frame Go's decoder reads.
var animatedWebP = []byte("RIFF\x24\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x02\x00\x00\x00\x00\x00\x00\x00\x00\x00ANIM\x06\x00\x00\x00\x00\x00\x00\x00\x00\x00")

func TestEmojiImagesOfEveryKind(t *testing.T) {
	still := squarePNG(t)
	cases := []struct {
		name, contentType string
		data              []byte
		animated, invalid bool
	}{
		{name: "APNG, acTL before IDAT", contentType: "image/png", data: withChunk(t, still, "IDAT", acTL), animated: true},
		{name: "acTL after IDAT", contentType: "image/png", data: withChunk(t, still, "IEND", acTL)},
		{name: "still WebP", contentType: "image/webp", data: stillWebP},
		{name: "animated WebP", contentType: "image/webp", data: animatedWebP, invalid: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkEmojiImage(tc.data, tc.contentType)
			if tc.invalid {
				if !errors.Is(err, chat.ErrInvalidInput) {
					t.Fatalf("err %v, want chat.ErrInvalidInput", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			checkStill(t, got, tc.animated)
		})
	}
}

// checkStill checks that exactly an animated image has a still, a PNG.
func checkStill(t *testing.T, got emojiImage, animated bool) {
	t.Helper()
	if got.animated != animated || got.animated != (got.still != nil) {
		t.Fatalf("animated %v, still %d bytes", got.animated, len(got.still))
	}
	if !got.animated {
		return
	}
	if _, err := png.Decode(bytes.NewReader(got.still)); err != nil {
		t.Errorf("the still: %v", err)
	}
}

func TestPNGChunkLengthsOutOfBounds(t *testing.T) {
	data := squarePNG(t)
	huge := append([]byte{}, data[:8]...)
	huge = append(huge, 0xff, 0xff, 0xff, 0xf0, 'z', 'z', 'z', 'z')
	huge = append(huge, acTL...)
	cases := map[string][]byte{
		"truncated in a chunk header": data[:12],
		"oversized length":            huge,
		"no signature":                data[:5],
	}
	for name, data := range cases {
		if hasPNGChunk(data, "acTL") {
			t.Errorf("%s: found acTL", name)
		}
	}
}

func TestADecoderPanicIsAnUnreadableImage(t *testing.T) {
	panics := codec{decode: func(io.Reader) (image.Image, error) { panic("crafted") }}
	if _, err := decodeFrame(panics, []byte{1}); err == nil {
		t.Fatal("a panic decoded")
	}
}

// FuzzEmojiImageWalkers runs only its seeds in go test; go test -fuzz
// explores further. The walkers must neither panic nor run past the data.
func FuzzEmojiImageWalkers(f *testing.F) {
	still := squarePNG(f)
	f.Add(still)
	f.Add(withChunk(f, still, "IDAT", acTL))
	f.Add(still[:12])
	var anim bytes.Buffer
	frames := &gif.GIF{}
	for range 2 {
		frames.Image = append(frames.Image, image.NewPaletted(image.Rect(0, 0, 2, 2), palette.Plan9))
		frames.Delay = append(frames.Delay, 1)
	}
	if err := gif.EncodeAll(&anim, frames); err != nil {
		f.Fatal(err)
	}
	f.Add(anim.Bytes())
	f.Add(anim.Bytes()[:20])
	f.Fuzz(func(t *testing.T, data []byte) {
		if n := gifFrames(data); n < 0 || n > len(data) {
			t.Errorf("%d frames in %d bytes", n, len(data))
		}
		hasPNGChunk(data, "acTL")
	})
}
