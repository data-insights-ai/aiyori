// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package lettertest holds the mails' golden files: a test compares what
// a letter writes with its file under testdata, and `go test -update`
// rewrites the files, whose diff the review then reads.
package lettertest

import (
	"bytes"
	"flag"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

var update = flag.Bool("update", false, "rewrite the mails' golden files")

// Golden fails t unless got is the content of path; with -update it
// writes got there.
func Golden(t *testing.T, path, got string) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // a golden file the test names
	if err != nil {
		t.Fatalf("%v (go test -update writes it)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from what the mail writes now (go test -update rewrites it):\n%s", path, got)
	}
}

// Brands are the two ways a mail looks: a workspace that kept Aiyori's
// name and has no logo, and one with its own name and logo.
func Brands(t *testing.T) map[string]delivery.Brand {
	t.Helper()
	return map[string]delivery.Brand{"aiyori": {Name: "Aiyori"}, "workspace": {Name: "Data Insights", Logo: Logo(t, 96, 48)}}
}

// Logo is a PNG of w × h pixels, as pictures.MailLogo writes one.
func Logo(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.NRGBA{R: 10, G: 31, B: 68, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Languages are the languages every mail speaks.
var Languages = []string{"en", "de", "es"}
