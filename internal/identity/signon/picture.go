// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"uuid"
)

// Pictures takes the picture a Google sign-on names as the person's
// avatar, unless they uploaded one; a failure is logged there and fails
// no sign-in. identity/pictures answers it.
type Pictures interface {
	TakeSignOnPicture(ctx context.Context, userID uuid.UUID, claim string)
}

// WithPictures has a sign-in hand its picture claim to pictures; without
// it a sign-in changes no avatar.
func WithPictures(pictures Pictures) Option {
	return func(s *Service) { s.pictures = pictures }
}

// takePicture hands a signed-in person's picture claim on, after the
// sign-in's commit. Inline, within the pictures' own short timeout: the
// work role, where a River job would run, holds no key to the avatars'
// store, and only a first or changed picture is fetched at all.
func (s *Service) takePicture(ctx context.Context, a SignOnAnswer, userID uuid.UUID) {
	// A Google Workspace answer (hd) without a picture is handed on too,
	// so pictures logs it: Google does not guarantee the claim, and a
	// missing picture is otherwise silent.
	if s.pictures == nil || a.Picture == "" && a.HostedDomain == "" {
		return
	}
	s.pictures.TakeSignOnPicture(context.WithoutCancel(ctx), userID, a.Picture)
}
