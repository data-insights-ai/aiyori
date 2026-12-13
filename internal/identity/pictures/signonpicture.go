// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// FetchPicture gets a sign-on picture from its address: one GET through
// the egress guard, following no redirect, of at most a small size and an
// image type, its ContentType detected from its bytes. internal/app gives
// it internal/egress's Client.Picture.
type FetchPicture func(ctx context.Context, address string) (AvatarUpload, error)

// WithSignOnPictures has a sign-on take the person's Google picture as
// their avatar through fetch, failures logged to logger; without it a
// sign-on changes no avatar.
func WithSignOnPictures(fetch FetchPicture, logger *slog.Logger) Option {
	return func(s *Service) { s.fetchPicture, s.logger = fetch, logger }
}

// signOnPictureTimeout bounds taking a sign-on picture, from the fetch to
// the stored version: the sign-in waits for it.
const signOnPictureTimeout = 5 * time.Second

// googlePictureHost is the host of Google's profile pictures,
// lh3.googleusercontent.com and its siblings; other googleusercontent.com
// hosts serve files people share, which a picture claim never names.
var googlePictureHost = regexp.MustCompile(`^lh[0-9]\.googleusercontent\.com$`)

// pictureSize asks Google's image server for a square of 256 pixels, the
// largest avatar size, in place of the claim's own (=s96-c).
const pictureSize = "=s256-c"

// ErrNotAGooglePicture: a picture claim's address is not on Google's
// picture hosts over https.
var ErrNotAGooglePicture = errors.New("pictures: not a Google profile picture")

// GooglePicture is the address SignOnAvatar fetches for a picture claim:
// https on a Google picture host, port 443, no credentials, query or
// fragment, the size suffix replaced by pictureSize.
func GooglePicture(claim string) (string, error) {
	u, err := url.Parse(claim)
	if err != nil || len(claim) > 2048 || u.Scheme != "https" || u.User != nil || u.Opaque != "" ||
		(u.Port() != "" && u.Port() != "443") || !googlePictureHost.MatchString(u.Hostname()) {
		return "", ErrNotAGooglePicture
	}
	path, _, _ := strings.Cut(u.EscapedPath(), "=")
	if len(path) < 2 {
		return "", ErrNotAGooglePicture
	}
	return "https://" + u.Hostname() + path + pictureSize, nil
}

// TakeSignOnPicture makes the picture a sign-on brought (Google's
// picture claim) the account's avatar, as SignOnAvatar does, and logs a
// Google sign-on without one and a failure, which fails no sign-in, with the picture's host only: its path
// names the person's picture.
func (s *Service) TakeSignOnPicture(ctx context.Context, userID uuid.UUID, claim string) {
	if claim == "" {
		if s.logger != nil {
			s.logger.InfoContext(ctx, "sign-on brought no picture", slog.String("user", userID.String()))
		}
		return
	}
	if err := s.SignOnAvatar(ctx, userID, claim); err != nil && s.logger != nil {
		host := ""
		if u, perr := url.Parse(claim); perr == nil {
			host = u.Hostname()
		}
		s.logger.WarnContext(ctx, "sign-on picture not taken", slog.String("user", userID.String()), slog.String("host", host), slog.Any("error", err))
	}
}

// pictureBackoff is how long a picture whose fetch failed is not fetched
// again, so every sign-in does not wait on a failing host anew.
const pictureBackoff = time.Hour

// maxFailedPictures bounds the failures remembered: past it those older
// than half the backoff are forgotten, and if that leaves it full, all.
const maxFailedPictures = 1024

// failedPictures remembers, in this process, when the fetch of a picture
// address (by its digest) failed.
type failedPictures struct {
	mu sync.Mutex
	at map[[sha256.Size]byte]time.Time
}

// recent reports whether the fetch of digest failed within pictureBackoff
// before now.
func (f *failedPictures) recent(digest [sha256.Size]byte, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, ok := f.at[digest]
	return ok && now.Sub(at) < pictureBackoff
}

// failed remembers a failed fetch of digest at now.
func (f *failedPictures) failed(digest [sha256.Size]byte, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.at == nil {
		f.at = map[[sha256.Size]byte]time.Time{}
	}
	if len(f.at) >= maxFailedPictures {
		for d, at := range f.at {
			if now.Sub(at) >= pictureBackoff/2 {
				delete(f.at, d)
			}
		}
		if len(f.at) >= maxFailedPictures {
			clear(f.at)
		}
	}
	f.at[digest] = now
}

// SignOnAvatar stores the picture of a Google sign-on, re-encoded as an
// upload is, apart from an upload: it is the avatar shown while the
// account has no upload, and shows as soon as the upload is removed. A
// picture whose address is the stored one's is not fetched again while
// an avatar is shown; a changed one replaces it. An address whose fetch
// failed is not fetched again for pictureBackoff. An empty claim changes
// nothing.
func (s *Service) SignOnAvatar(ctx context.Context, userID uuid.UUID, claim string) error {
	if s.fetchPicture == nil || claim == "" {
		return nil
	}
	address, err := GooglePicture(claim)
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(address))
	profile, err := s.store.ProfileOf(ctx, userID)
	if err != nil && !errors.Is(err, identity.ErrNotFound) {
		return err
	}
	if profile.HasAvatar() && bytes.Equal(profile.AvatarPicture, digest[:]) || s.failures.recent(digest, s.kernel.Now()) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, signOnPictureTimeout)
	defer cancel()
	sizes, err := s.fetchSizes(ctx, address)
	if err != nil {
		s.failures.failed(digest, s.kernel.Now())
		return err
	}
	return s.storeSignOnPicture(ctx, userID, sizes, digest[:])
}

// fetchSizes fetches a picture and renders it as an avatar.
func (s *Service) fetchSizes(ctx context.Context, address string) (map[int][]byte, error) {
	in, err := s.fetchPicture(ctx, address)
	if err != nil {
		return nil, fmt.Errorf("fetch the picture: %w", err)
	}
	data, err := readAvatar(in)
	if err != nil {
		return nil, err
	}
	return renderAvatar(data, in.ContentType)
}

// storeSignOnPicture stores a rendered sign-on picture apart, and where
// the avatar shown is read unless an upload is shown, under the account's
// upload slot, and then records it.
func (s *Service) storeSignOnPicture(ctx context.Context, userID uuid.UUID, sizes map[int][]byte, digest []byte) error {
	release, err := s.uploads.Acquire(ctx, userID)
	if err != nil {
		return err
	}
	defer release()
	if err := s.putSizes(ctx, sizes, userID, identity.SignOnAvatarKey); err != nil {
		return err
	}
	profile, err := s.store.ProfileOf(ctx, userID)
	if err != nil && !errors.Is(err, identity.ErrNotFound) {
		return err
	}
	if !profile.HasAvatar() || profile.AvatarSource == identity.AvatarSignOn {
		if err := s.putSizes(ctx, sizes, userID, identity.AvatarKey); err != nil {
			return err
		}
	}
	version := uuid.NewV7()
	return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if _, err := tx.SetSignOnAvatar(ctx, userID, version, digest, s.kernel.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.ProfileEvent(userID))
	})
}
