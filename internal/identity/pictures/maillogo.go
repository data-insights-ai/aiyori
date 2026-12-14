// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
)

// MailLogoSide is the most pixels a side of the logo a mail carries: twice
// the 48 px its header shows, for sharp screens, and a few KiB at most.
const MailLogoSide = 96

// MailLogo returns the workspace's logo for a mail: the stored logo, which
// the service encoded itself, scaled to fit MailLogoSide and encoded again
// as a PNG, so a mail never carries more than a small image of known
// pixels and never a remote one. identity.ErrNotFound when there is none.
// It checks no caller: the mails of every person show it.
func (s *Service) MailLogo(ctx context.Context) ([]byte, error) {
	logo, err := s.store.WorkspaceLogo(ctx)
	if err != nil {
		return nil, err
	}
	return smallPNG(logo.PNG, MailLogoSide)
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
