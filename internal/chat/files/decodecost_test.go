// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"errors"
	"image"
	"image/color"
	"testing"
)

// jpegHeader is a JPEG's start, JFIF segment and frame header of 5000 by 5000 pixels in
// three components at full resolution, SOF2 when progressive.
func jpegHeader(progressive bool) []byte {
	sof := byte(0xc0)
	if progressive {
		sof = 0xc2
	}
	return []byte{
		0xff, 0xd8, // SOI
		0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0, // APP0 JFIF
		0xff, sof, 0, 17, 8, 0x13, 0x88, 0x13, 0x88, 3, 1, 0x11, 0, 2, 0x11, 0, 3, 0x11, 0, // SOFn
	}
}

// A progressive JPEG holds its coefficients until the last scan, five
// times what its pixels need: one of 25 million pixels gets no thumbnail,
// while a baseline one of that size is decoded.
func TestAProgressiveJPEGIsBoundedByWhatItsDecodeHolds(t *testing.T) {
	if _, err := scaledImage(jpegHeader(true), "image/jpeg"); !errors.Is(err, errTooManyPixels) {
		t.Errorf("progressive: %v, want too many pixels", err)
	}
	if _, err := scaledImage(jpegHeader(false), "image/jpeg"); err == nil || errors.Is(err, errTooManyPixels) {
		t.Errorf("baseline: %v, want a decode that fails on the missing data", err)
	}
}

// An interlaced PNG and a lossless WebP hold about twice their pixels'
// NRGBA while they decode, so they count 8 bytes a pixel; a lossy WebP
// with losslessly compressed alpha 10.
func TestInterlacedPNGAndWebPCountWhatTheirDecodeHolds(t *testing.T) {
	config := image.Config{Width: 100, Height: 100, ColorModel: color.NRGBAModel}
	png := make([]byte, 33)
	if got := decodeCost(png, config, "png"); got != 40000 {
		t.Errorf("a PNG: %d", got)
	}
	png[28] = 1 // Adam7
	if got := decodeCost(png, config, "png"); got != 80000 {
		t.Errorf("an interlaced PNG: %d", got)
	}
	webp := func(chunks ...string) []byte {
		out := []byte("RIFF\x00\x00\x00\x00WEBP")
		for _, c := range chunks {
			out = append(out, c...)
		}
		return out
	}
	if got := decodeCost(webp("VP8 \x00\x00\x00\x00"), config, "webp"); got != 40000 {
		t.Errorf("a lossy WebP: %d", got)
	}
	if got := decodeCost(webp("VP8L\x00\x00\x00\x00"), config, "webp"); got != 80000 {
		t.Errorf("a lossless WebP: %d", got)
	}
	if got := decodeCost(webp("VP8X\x02\x00\x00\x00..", "ALPH\x01\x00\x00\x00\x01\x00", "VP8 \x00\x00\x00\x00"), config, "webp"); got != 100000 {
		t.Errorf("a lossy WebP with lossless alpha: %d", got)
	}
	if got := decodeCost(webp("ALPH\x01\x00\x00\x00\x00\x00", "VP8 \x00\x00\x00\x00"), config, "webp"); got != 40000 {
		t.Errorf("a lossy WebP with raw alpha: %d", got)
	}
}
