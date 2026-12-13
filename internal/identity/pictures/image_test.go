// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"errors"
	"image"
	"io"
	"os"
	"runtime"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The costliest images of maxAvatarSide pixels a decoder takes: their
// allocations, decoding and resizing included, stay in avatarDecodeMemory.
// Not parallel: the count is the process's.
func TestDecodingTheWorstImagesStaysInItsBudget(t *testing.T) {
	for name, contentType := range map[string]string{
		"worst-cmyk-progressive.jpg":  "image/jpeg",
		"worst-rgba16-interlaced.png": "image/png",
		"worst-lossless.webp":         "image/webp",
	} {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, err := renderAvatar(data, contentType); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		runtime.ReadMemStats(&after)
		used := after.TotalAlloc - before.TotalAlloc
		t.Logf("%s: %d MiB", name, used>>20)
		if used > avatarDecodeMemory {
			t.Errorf("%s allocated %d MiB, more than %d", name, used>>20, avatarDecodeMemory>>20)
		}
	}
}

// A decoder that panics on a crafted file refuses it like a broken one.
func TestADecoderPanicRefusesTheImage(t *testing.T) {
	codecs["image/x-test"] = codec{
		config: func(io.Reader) (image.Config, error) { return image.Config{Width: 1, Height: 1}, nil },
		decode: func(io.Reader) (image.Image, error) { panic("index out of range") },
	}
	t.Cleanup(func() { delete(codecs, "image/x-test") })
	if _, err := renderAvatar([]byte("x"), "image/x-test"); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("decode panic: %v", err)
	}
	codecs["image/x-test"] = codec{config: func(io.Reader) (image.Config, error) { panic("bad header") }}
	if _, err := renderAvatar([]byte("x"), "image/x-test"); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("config panic: %v", err)
	}
}
