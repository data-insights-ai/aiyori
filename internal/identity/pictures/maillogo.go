// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"sync"
	"time"
)

// MailLogoSide is the most pixels a side of the logo a mail carries: twice
// the 48 px its header shows, for sharp screens, and a few KiB at most.
const MailLogoSide = 96

// MailLogo returns the workspace's logo of version (the workspace's
// LogoUpdatedAt) for a mail: the stored logo, which the service encoded
// itself, scaled to fit MailLogoSide and encoded again as a PNG, so a mail
// never carries more than a small image of known pixels and never a
// remote one. The last one is kept by its version, so a bulk invitation
// reads and encodes the logo once. identity.ErrNotFound when there is
// none. It checks no caller: the mails of every person show it.
func (s *Service) MailLogo(ctx context.Context, version time.Time) ([]byte, error) {
	if logo, ok := s.mailLogo.get(version); ok {
		return logo, nil
	}
	stored, err := s.store.WorkspaceLogo(ctx)
	if err != nil {
		return nil, err
	}
	logo, err := smallPNG(stored.PNG, MailLogoSide)
	if err != nil {
		return nil, err
	}
	s.mailLogo.put(stored.UpdatedAt, logo)
	return logo, nil
}

// mailLogo is the last mail logo encoded, by the version it was made of.
type mailLogo struct {
	mu      sync.Mutex
	version time.Time
	png     []byte
}

func (c *mailLogo) get(version time.Time) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.png, c.png != nil && c.version.Equal(version)
}

func (c *mailLogo) put(version time.Time, png []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.version, c.png = version, png
}

// smallPNG decodes a PNG the service encoded and encodes it again fit
// into side.
func smallPNG(stored []byte, side int) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(stored))
	if err != nil {
		return nil, fmt.Errorf("decode the stored logo: %w", err)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, fit(img, side)); err != nil {
		return nil, fmt.Errorf("encode the logo: %w", err)
	}
	return out.Bytes(), nil
}
