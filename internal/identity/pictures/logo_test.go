// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

func TestOnlyAdminsChangeTheLogo(t *testing.T) {
	h := newHarness(t)
	h.Admin()
	bob := h.As(h.Member().Token)
	if _, err := h.pictures.SetWorkspaceLogo(bob, bytes.NewReader(pngOf(t, 10, 10))); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("member logo: %v", err)
	}
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestALogoIsScaledAndStoredAsANewPNG(t *testing.T) {
	log := &audittest.Recorder{}
	h := newHarness(t, identity.WithAudit(log))
	admin := h.As(h.Admin().Token)
	w, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(pngOf(t, 1024, 512)))
	if err != nil || w.LogoUpdatedAt == nil {
		t.Fatalf("set logo: %+v, %v", w, err)
	}
	logo, err := h.pictures.WorkspaceLogo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(logo.PNG))
	if err != nil || format != "png" || cfg.Width != 512 || cfg.Height != 256 {
		t.Errorf("stored logo %s %dx%d, %v", format, cfg.Width, cfg.Height, err)
	}
	if err := h.pictures.DeleteWorkspaceLogo(admin); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pictures.WorkspaceLogo(context.Background()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("logo after delete: %v", err)
	}
	if got := log.Actions(); len(got) < 2 || got[len(got)-2] != audit.WorkspaceLogoSet || got[len(got)-1] != audit.WorkspaceLogoDeleted {
		t.Errorf("audit %v", got)
	}
}

func TestOnlyRasterImagesBecomeALogo(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	huge := image.NewNRGBA(image.Rect(0, 0, 2049, 1))
	var hugePNG bytes.Buffer
	if err := png.Encode(&hugePNG, huge); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{
		"svg":         []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"html":        []byte("<html><script>alert(1)</script></html>"),
		"too wide":    hugePNG.Bytes(),
		"too large":   make([]byte, pictures.MaxLogoUpload+1),
		"cut off png": pngOf(t, 10, 10)[:40],
	} {
		if _, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(body)); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s: %v, want ErrInvalidInput", name, err)
		}
	}
}

func TestALogoMayBeAJPEGOrAGIF(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	img := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	var jpg, gifImage bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gifImage, img, nil); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"jpeg": jpg.Bytes(), "gif": gifImage.Bytes()} {
		if _, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(body)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
