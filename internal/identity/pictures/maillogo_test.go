// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

func TestAMailCarriesTheLogoAsASmallPNG(t *testing.T) {
	h := newHarness(t)
	if _, err := h.pictures.MailLogo(context.Background()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("mail logo without a logo: %v", err)
	}
	admin := h.As(h.Admin().Token)
	if _, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(pngOf(t, 1024, 512))); err != nil {
		t.Fatal(err)
	}
	small, err := h.pictures.MailLogo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(small))
	if err != nil || format != "png" || cfg.Width != pictures.MailLogoSide || cfg.Height != pictures.MailLogoSide/2 {
		t.Errorf("mail logo %s %dx%d, %v", format, cfg.Width, cfg.Height, err)
	}
}
