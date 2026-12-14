// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

func TestAMailCarriesTheLogoAsASmallPNG(t *testing.T) {
	h := newHarness(t)
	if _, err := h.pictures.MailLogo(context.Background(), time.Time{}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("mail logo without a logo: %v", err)
	}
	admin := h.As(h.Admin().Token)
	w, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(pngOf(t, 1024, 512)))
	if err != nil {
		t.Fatal(err)
	}
	small, err := h.pictures.MailLogo(context.Background(), *w.LogoUpdatedAt)
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(small))
	if err != nil || format != "png" || cfg.Width != pictures.MailLogoSide || cfg.Height != pictures.MailLogoSide/2 {
		t.Errorf("mail logo %s %dx%d, %v", format, cfg.Width, cfg.Height, err)
	}
}

// The mail logo is kept by its version: the mails of a bulk invitation
// read and encode it once, and a new logo, a new version, is read anew.
func TestTheMailLogoIsKeptByItsVersion(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	w, err := h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(pngOf(t, 1024, 512)))
	if err != nil {
		t.Fatal(err)
	}
	first, err := h.pictures.MailLogo(t.Context(), *w.LogoUpdatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SetWorkspaceLogo(t.Context(), pictures.Logo{}); err != nil { // behind the service's back
		t.Fatal(err)
	}
	kept, err := h.pictures.MailLogo(t.Context(), *w.LogoUpdatedAt)
	if err != nil || !bytes.Equal(kept, first) {
		t.Errorf("the same version was read again: %v", err)
	}
	h.Advance(time.Minute)
	w, err = h.pictures.SetWorkspaceLogo(admin, bytes.NewReader(pngOf(t, 512, 1024)))
	if err != nil {
		t.Fatal(err)
	}
	newer, err := h.pictures.MailLogo(t.Context(), *w.LogoUpdatedAt)
	if err != nil || bytes.Equal(newer, first) {
		t.Errorf("a new logo kept the old one: %v", err)
	}
}
