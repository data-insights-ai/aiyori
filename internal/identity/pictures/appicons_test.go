// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

// solidPNG is a w × h logo in one opaque color.
func solidPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var (
	logoRed = color.NRGBA{R: 255, A: 255}
	ground  = color.NRGBA{R: 0xf4, G: 0xef, B: 0xe3, A: 255}
)

func iconOf(t *testing.T, h *harness, icon pictures.AppIcon) (*image.NRGBA, pictures.LogoSquare) {
	t.Helper()
	f, err := h.pictures.AppIcon(context.Background(), icon)
	if err != nil {
		t.Fatalf("%s: %v", icon, err)
	}
	img, format, err := image.Decode(bytes.NewReader(f.PNG))
	if err != nil || format != "png" {
		t.Fatalf("%s: %s, %v", icon, format, err)
	}
	// An opaque PNG decodes as RGBA; the checks read straight colors.
	nrgba := image.NewNRGBA(img.Bounds())
	draw.Draw(nrgba, nrgba.Rect, img, image.Point{}, draw.Src)
	return nrgba, f
}

func near(a, b color.NRGBA) bool {
	d := func(x, y uint8) bool { return math.Abs(float64(x)-float64(y)) <= 2 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B) && d(a.A, b.A)
}

// redBounds is the box of the pixels that are mostly the logo's logoRed.
func redBounds(img *image.NRGBA) image.Rectangle {
	var box image.Rectangle
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if c := img.NRGBAAt(x, y); c.R > 200 && c.G < 100 && c.A > 200 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

func TestTheAppsIconsAreMadeFromTheLogo(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	if _, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(solidPNG(t, 400, 200, logoRed))); err != nil {
		t.Fatal(err)
	}
	for icon, side := range map[pictures.AppIcon]int{
		pictures.IconAny192: 192, pictures.IconAny512: 512, pictures.IconMaskable192: 192,
		pictures.IconMaskable512: 512, pictures.IconAppleTouch: 180,
	} {
		img, f := iconOf(t, h, icon)
		if img.Rect.Dx() != side || img.Rect.Dy() != side || f.Version == "" {
			t.Errorf("%s: %v, version %q", icon, img.Rect, f.Version)
		}
	}

	// For any use: the logo as wide as the icon, centered, on transparency.
	anyIcon, _ := iconOf(t, h, pictures.IconAny512)
	if box := redBounds(anyIcon); box.Dx() < 510 || box.Min.Y < 120 || box.Max.Y > 392 {
		t.Errorf("any: logo at %v", box)
	}
	if c := anyIcon.NRGBAAt(256, 10); c.A != 0 {
		t.Errorf("any: above the logo %v, want transparent", c)
	}

	// Maskable: opaque ground, the logo's corners inside the safe circle
	// of 80 % (radius 204.8 of 512).
	mask, _ := iconOf(t, h, pictures.IconMaskable512)
	for _, at := range []image.Point{{0, 0}, {511, 511}, {256, 20}, {20, 256}} {
		if c := mask.NRGBAAt(at.X, at.Y); !near(c, ground) {
			t.Errorf("maskable at %v: %v, want the ground", at, c)
		}
	}
	box := redBounds(mask)
	for _, corner := range []image.Point{box.Min, {box.Max.X, box.Min.Y}, {box.Min.X, box.Max.Y}, box.Max} {
		if r := math.Hypot(float64(corner.X-256), float64(corner.Y-256)); r > 0.4*512+1 {
			t.Errorf("maskable: logo corner %v is %.1f from the center, outside the safe zone", corner, r)
		}
	}
	if box.Dx() < 350 {
		t.Errorf("maskable: logo only %v wide", box)
	}

	// iOS: opaque ground, a margin of 10 %.
	apple, _ := iconOf(t, h, pictures.IconAppleTouch)
	if c := apple.NRGBAAt(0, 90); !near(c, ground) {
		t.Errorf("apple: edge %v, want the ground", c)
	}
	if box := redBounds(apple); box.Min.X < 17 || box.Max.X > 163 || box.Dx() < 140 {
		t.Errorf("apple: logo at %v, want within a margin of 18", box)
	}
}

func TestTheAppsIconsAreDrawnAgainForANewLogo(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	if _, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(solidPNG(t, 64, 64, logoRed))); err != nil {
		t.Fatal(err)
	}
	first, before := iconOf(t, h, pictures.IconMaskable192)
	again, cached := iconOf(t, h, pictures.IconMaskable192)
	if before.Version != cached.Version || !bytes.Equal(first.Pix, again.Pix) {
		t.Error("the same logo gave another icon")
	}
	h.Advance(time.Minute)
	blue := color.NRGBA{B: 255, A: 255}
	if _, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(solidPNG(t, 64, 64, blue))); err != nil {
		t.Fatal(err)
	}
	icon, after := iconOf(t, h, pictures.IconMaskable192)
	if after.Version == before.Version || !near(icon.NRGBAAt(96, 96), blue) {
		t.Errorf("after a new logo: version %q (was %q), center %v", after.Version, before.Version, icon.NRGBAAt(96, 96))
	}
	a, err := h.pictures.AppIdentity(context.Background())
	if err != nil || a.IconVersion != after.Version {
		t.Errorf("the manifest names icons %q, they are %q: %v", a.IconVersion, after.Version, err)
	}
	if err := h.pictures.DeleteWorkspaceLogo(admin); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pictures.AppIcon(context.Background(), pictures.IconMaskable192); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("icon without a logo: %v", err)
	}
}

func TestWithoutALogoTheAppHasNoIconsOfItsOwn(t *testing.T) {
	h := newHarness(t)
	h.Admin()
	a, err := h.pictures.AppIdentity(context.Background())
	if err != nil || a.IconVersion != "" || a.Name == "" {
		t.Errorf("identity %+v, %v", a, err)
	}
	for _, icon := range []pictures.AppIcon{pictures.IconAppleTouch, "logo", "../icon-192"} {
		if _, err := h.pictures.AppIcon(context.Background(), icon); !errors.Is(err, identity.ErrNotFound) {
			t.Errorf("%s: %v", icon, err)
		}
	}
}

func TestALogoSquareHasABoundedSide(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	if _, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(solidPNG(t, 64, 32, logoRed))); err != nil {
		t.Fatal(err)
	}
	for _, side := range []int{pictures.MinLogoSquare - 1, pictures.MaxLogoSquare + 1} {
		if _, err := h.pictures.Logo(context.Background(), side, pictures.LogoPlain); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("side %d: %v", side, err)
		}
	}
	square, err := h.pictures.Logo(context.Background(), 48, pictures.LogoTile)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(square.PNG))
	if err != nil || cfg.Width != 48 || cfg.Height != 48 {
		t.Errorf("a mail's square: %+v, %v", cfg, err)
	}
}
