// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"encoding/binary"
	"image"
	"image/color"
)

// thumbnailBudget is the memory one decode for a thumbnail may hold, so
// the thumbnailing slots together stay well inside the api container's
// memory (deploy/compose/compose.yaml): the pixel count alone lets a
// progressive JPEG, which keeps every coefficient until its last scan,
// take several times what its pixels need.
const thumbnailBudget = 160 << 20

// decodeCost is how many bytes decoding the image takes at most, by its
// format: a JPEG's components at their sampling, with 4 bytes a sample of
// coefficients when progressive; a PNG by its color model; a GIF's first
// frame, a byte a pixel (image/gif decodes no other). An
// interlaced PNG, which image/png decodes pass by pass into images of
// their own before it combines them, counts 8 bytes a pixel (a 16-bit
// one twice its 8); a WebP by its chunks (webpCost).
func decodeCost(data []byte, config image.Config, format string) int64 {
	pixels := int64(config.Width) * int64(config.Height)
	switch format {
	case "jpeg":
		return jpegCost(data, pixels)
	case "gif":
		return pixels
	case "webp":
		return webpCost(data, pixels)
	case "png":
		cost := pngCost(config.ColorModel, pixels)
		// The IHDR chunk's interlace method, after the signature (8), its
		// length and type (8) and width to filter method (12).
		if len(data) > 28 && data[28] != 0 {
			return max(8*pixels, 2*cost)
		}
		return cost
	}
	return 4 * pixels
}

// pngCost is what a PNG's decoded image holds by its color model.
func pngCost(model color.Model, pixels int64) int64 {
	switch model {
	case color.GrayModel:
		return pixels
	case color.Gray16Model:
		return 2 * pixels
	case color.RGBA64Model, color.NRGBA64Model:
		return 8 * pixels
	}
	if _, ok := model.(color.Palette); ok {
		return pixels
	}
	return 4 * pixels
}

// jpegCost reads the frame header (SOFn) for whether the JPEG is
// progressive and its components' sampling. A header it cannot read
// counts as the worst case, 4 progressive components at full resolution.
func jpegCost(data []byte, pixels int64) int64 {
	progressive, samples, ok := jpegFrame(data)
	if !ok {
		return 4 * 5 * pixels
	}
	perSample := int64(1)
	if progressive {
		perSample += 4
	}
	return int64(samples*float64(pixels)) * perSample
}

// jpegFrame finds the frame header and returns whether it is progressive
// (SOF2) and how many samples a pixel has over all components, each at its
// sampling relative to the largest.
func jpegFrame(data []byte) (progressive bool, samples float64, ok bool) {
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xff {
			return false, 0, false
		}
		if data[i+1] == 0xff { // a fill byte
			i++
			continue
		}
		marker, n := data[i+1], int(binary.BigEndian.Uint16(data[i+2:]))
		if marker >= 0xc0 && marker <= 0xcf && marker != 0xc4 && marker != 0xc8 && marker != 0xcc {
			samples, ok := frameSamples(data[i+4 : min(len(data), i+2+n)])
			return marker == 0xc2, samples, ok
		}
		i += 2 + n
	}
	return false, 0, false
}

// frameSamples sums the components' sampling of a frame header's body.
func frameSamples(sof []byte) (float64, bool) {
	if len(sof) < 6 || sof[5] == 0 || len(sof) < 6+3*int(sof[5]) {
		return 0, false
	}
	n := int(sof[5])
	var hmax, vmax int
	for c := range n {
		hv := sof[6+3*c+1]
		hmax, vmax = max(hmax, int(hv>>4)), max(vmax, int(hv&0x0f))
	}
	if hmax == 0 || vmax == 0 {
		return 0, false
	}
	var total float64
	for c := range n {
		hv := sof[6+3*c+1]
		total += float64(int(hv>>4)*int(hv&0x0f)) / float64(hmax*vmax)
	}
	return total, true
}

// webpCost walks the RIFF chunks after the WebP's header. Its result is
// NRGBA (4 bytes a pixel); a lossless image (VP8L) holds its ARGB pixels
// beside it, 8 in all; a lossy one whose alpha is compressed losslessly
// (ALPH, method 1) decodes that alpha through VP8L into a full NRGBA
// image of its own besides the YCbCr planes, 10 in all.
func webpCost(data []byte, pixels int64) int64 {
	for i := 12; i+8 <= len(data); {
		switch string(data[i : i+4]) {
		case "VP8L":
			return 8 * pixels
		case "ALPH":
			if i+8 < len(data) && data[i+8]&3 == 1 {
				return 10 * pixels
			}
		}
		n := int(binary.LittleEndian.Uint32(data[i+4:]))
		if n < 0 || n > len(data) {
			break
		}
		i += 8 + n + n&1 // chunks are padded to an even size
	}
	return 4 * pixels
}
