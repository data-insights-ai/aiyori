// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxAvatarSize bounds an uploaded avatar image, in bytes.
// internal/app/limits/bodies.go and deploy/web/Caddyfile allow the body a little
// more.
const MaxAvatarSize = 5 << 20

// AvatarType is the type of every stored avatar: re-encoded, whatever came.
const AvatarType = "image/png"

// avatarTimeout bounds decoding, resizing and storing an avatar once its
// bytes are in; a client that leaves then does not cut it short.
const avatarTimeout = 30 * time.Second

// AvatarUpload is an image as it arrives. ContentType is detected from the
// bytes by the adapter, never what the client claims.
type AvatarUpload struct {
	ContentType string
	Body        io.Reader
}

// AvatarFile is one stored size of an avatar. Body is nil when the caller
// knows this version already.
type AvatarFile struct {
	Version uuid.UUID
	Body    io.ReadCloser
}

// SetAvatar makes an image the caller's avatar: PNG, JPEG, GIF or WebP of
// at most MaxAvatarSize, cut to a centered square, resized to
// identity.AvatarSizes and re-encoded as PNG, which leaves its metadata (EXIF,
// location) behind. At most DefaultMaxAvatarUploads are decoded at once, one
// per account, each allocating up to avatarDecodeMemory; more wait until
// ctx ends.
func (s *Service) SetAvatar(ctx context.Context, in AvatarUpload) (identity.Person, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Person{}, err
	}
	if err := s.setAvatar(ctx, p.UserID, in); err != nil {
		return identity.Person{}, err
	}
	return s.people.Profile(context.WithoutCancel(ctx), p.UserID)
}

// ImportAvatar makes an image an imported account's avatar
// (internal/modules/imports), with the checks of SetAvatar, while it has
// no upload: one the person set in Aiyori stays, also when an import runs
// again. It checks no caller: the imports module allows only admins.
func (s *Service) ImportAvatar(ctx context.Context, userID uuid.UUID, in AvatarUpload) error {
	profile, err := s.store.ProfileOf(ctx, userID)
	switch {
	case errors.Is(err, identity.ErrNotFound):
	case err != nil, profile.HasAvatar() && profile.AvatarSource == identity.AvatarUploaded:
		return err
	}
	return s.setAvatar(ctx, userID, in)
}

// setAvatar checks, renders and stores an uploaded avatar of an account.
func (s *Service) setAvatar(ctx context.Context, userID uuid.UUID, in AvatarUpload) error {
	// The bytes come in before a slot is taken, so a slow client holds no
	// slot; the slots bound the decoding, which is what costs memory.
	data, err := readAvatar(in)
	if err != nil {
		return err
	}
	release, err := s.uploads.Acquire(ctx, userID)
	if err != nil {
		return err
	}
	defer release()
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), avatarTimeout)
	defer cancel()
	sizes, err := renderAvatar(data, in.ContentType)
	if err != nil {
		return err
	}
	if err := s.putSizes(work, sizes, userID, identity.AvatarKey); err != nil {
		return err
	}
	version := uuid.NewV7()
	return identity.InTxAs(work, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.SetAvatar(ctx, userID, version, s.kernel.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.ProfileEvent(userID))
	})
}

// readAvatar reads an image of a type it decodes, of at most MaxAvatarSize.
func readAvatar(in AvatarUpload) ([]byte, error) {
	if _, ok := codecs[in.ContentType]; !ok {
		return nil, fmt.Errorf("%w: image: PNG, JPEG, GIF or WebP only", identity.ErrInvalidInput)
	}
	data, err := io.ReadAll(io.LimitReader(in.Body, MaxAvatarSize+1))
	if err != nil {
		return nil, fmt.Errorf("read the image: %w", err)
	}
	if len(data) > MaxAvatarSize {
		return nil, fmt.Errorf("%w: at most %d MiB", identity.ErrTooLarge, MaxAvatarSize>>20)
	}
	return data, nil
}

// putSizes writes every size of a rendered avatar under key. The keys
// stay the same across versions, so an old avatar leaves nothing behind;
// the version in the profile changes only after all sizes are written.
// The caller holds the account's upload slot, so no other avatar of the
// account is written meanwhile.
func (s *Service) putSizes(ctx context.Context, sizes map[int][]byte, userID uuid.UUID, key func(uuid.UUID, int) string) error {
	if s.kernel.Avatars() == nil {
		return errors.New("identity: no avatar storage configured")
	}
	for _, size := range identity.AvatarSizes {
		meta := storage.ObjectMeta{ContentType: AvatarType}
		if err := s.kernel.Avatars().Put(ctx, key(userID, size), bytes.NewReader(sizes[size]), meta); err != nil {
			return fmt.Errorf("store the avatar: %w", err)
		}
	}
	return nil
}

// RemoveAvatar takes the caller's avatar shown away: an upload, after
// which their Google picture shows at once if a sign-on stored one, else
// the Google picture, after which initials show until they upload one or
// their next Google sign-in brings it back (SignOnAvatar). It holds the
// account's upload slot, so a sign-on or upload under way keeps its
// files.
func (s *Service) RemoveAvatar(ctx context.Context) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	release, err := s.uploads.Acquire(ctx, p.UserID)
	if err != nil {
		return err
	}
	defer release()
	profile, err := s.store.ProfileOf(ctx, p.UserID)
	if errors.Is(err, identity.ErrNotFound) || err == nil && !profile.HasAvatar() {
		return nil
	}
	if err != nil {
		return err
	}
	// The Google picture goes where the shown one is read before its
	// version is shown again.
	google := profile.AvatarSource == identity.AvatarUploaded && profile.AvatarPicture != nil
	if google {
		if err := s.showSignOnPicture(ctx, p.UserID); err != nil {
			return err
		}
	}
	var removed identity.AvatarSource
	if err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if removed, err = tx.RemoveAvatar(ctx, p.UserID, s.kernel.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.ProfileEvent(p.UserID))
	}); err != nil {
		return err
	}
	if google && removed == identity.AvatarUploaded {
		return nil
	}
	// Nothing refers to the files any more; should a delete fail, a retry
	// or the next upload replaces them.
	return s.kernel.DropAvatar(ctx, p.UserID, removed == identity.AvatarUploaded)
}

// showSignOnPicture copies the stored sign-on picture to where the avatar
// shown is read.
func (s *Service) showSignOnPicture(ctx context.Context, userID uuid.UUID) error {
	blobs := s.kernel.Avatars()
	if blobs == nil {
		return errors.New("identity: no avatar storage configured")
	}
	for _, size := range identity.AvatarSizes {
		body, meta, err := blobs.Get(ctx, identity.SignOnAvatarKey(userID, size))
		if err != nil {
			return fmt.Errorf("read the sign-on picture: %w", err)
		}
		err = blobs.Put(ctx, identity.AvatarKey(userID, size), body, meta)
		_ = body.Close() // read to its end by Put
		if err != nil {
			return fmt.Errorf("show the sign-on picture: %w", err)
		}
	}
	return nil
}

// Avatar opens one size of an enabled account's avatar for everyone signed
// in. known is the version the caller has (from an ETag); when it is the
// current one, the file is not opened. At most WithMaxAvatarDownloads are
// open at once; the caller closes Body, which frees its slot.
func (s *Service) Avatar(ctx context.Context, userID uuid.UUID, size int, known uuid.UUID) (AvatarFile, error) {
	if !slices.Contains(identity.AvatarSizes, size) {
		return AvatarFile{}, fmt.Errorf("%w: size: one of %v", identity.ErrInvalidInput, identity.AvatarSizes)
	}
	person, err := s.people.Profile(ctx, userID)
	if err != nil {
		return AvatarFile{}, err
	}
	if !person.HasAvatar() || s.kernel.Avatars() == nil {
		return AvatarFile{}, identity.ErrNotFound
	}
	if person.Avatar == known {
		return AvatarFile{Version: known}, nil
	}
	caller, _ := identity.PrincipalFrom(ctx) // Profile checked it
	release, err := s.downloads.Acquire(ctx, caller.UserID)
	if err != nil {
		return AvatarFile{}, err
	}
	body, _, err := s.kernel.Avatars().Get(ctx, identity.AvatarKey(userID, size))
	if err != nil {
		release()
		if errors.Is(err, storage.ErrObjectNotFound) {
			return AvatarFile{}, identity.ErrNotFound
		}
		return AvatarFile{}, fmt.Errorf("read the avatar: %w", err)
	}
	return AvatarFile{Version: person.Avatar, Body: &slotReader{ReadCloser: body, release: release}}, nil
}

// slotReader gives its slot back when the caller closes it.
type slotReader struct {
	io.ReadCloser
	release func()
}

func (r *slotReader) Close() error {
	defer r.release()
	return r.ReadCloser.Close()
}
