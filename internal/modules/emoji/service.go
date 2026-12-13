// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emoji

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// List lists the workspace's custom emoji by name, for everyone signed
// in, and whether the caller may add one: those after the name after, at
// most limit, and the name to go on from (empty after the last); a limit
// of 0 lists them all, which the workspace's cap (Ports.Max) bounds.
func (s *Service) List(ctx context.Context, after string, limit int) ([]CustomEmoji, string, bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, "", false, err
	}
	if after != "" && !reactions.CustomEmojiName(after) {
		return nil, "", false, fmt.Errorf("%w: cursor: not one of this list", chat.ErrInvalidInput)
	}
	list, err := s.p.Store.List(ctx)
	if err != nil {
		return nil, "", false, err
	}
	list = slices.DeleteFunc(list, func(e CustomEmoji) bool { return e.Name <= after })
	next := ""
	if limit > 0 && len(list) > limit {
		list, next = list[:limit], list[limit-1].Name
	}
	may, err := s.mayAdd(ctx, p)
	return list, next, may, err
}

// mayAdd: as the workspace's EmojiCreation allows, never a key limited to
// channels, as the emoji is the whole workspace's.
func (s *Service) mayAdd(ctx context.Context, p identity.Principal) (bool, error) {
	if p.Limited() {
		return false, nil
	}
	rules, err := s.p.Workspace.Workspace(ctx)
	if err != nil {
		return false, fmt.Errorf("read the workspace rules: %w", err)
	}
	return rules.EmojiCreation == "" || rules.EmojiCreation.Allows(p), nil
}

// checkName refuses a name a custom emoji may not have, in chat's syntax
// of its token.
func checkName(name string) error {
	if !reactions.CustomEmojiName(name) {
		return fmt.Errorf("%w: name: 2 to 32 lower-case letters, digits, _ or -", chat.ErrInvalidInput)
	}
	return nil
}

// Add checks an image (checkEmojiImage) of the type Detect names from its
// bytes, never what a client claims, and keeps it under a name, as the workspace's
// EmojiCreation allows. The blobs are stored before the row, so no row
// names a missing image; a refused row takes its blobs back.
func (s *Service) Add(ctx context.Context, name string, body io.Reader) (CustomEmoji, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return CustomEmoji{}, err
	}
	switch may, err := s.mayAdd(ctx, p); {
	case err != nil:
		return CustomEmoji{}, err
	case !may:
		return CustomEmoji{}, chat.ErrForbidden
	}
	if err := checkName(name); err != nil {
		return CustomEmoji{}, err
	}
	switch _, err := s.p.Store.ByName(ctx, name); {
	case err == nil:
		return CustomEmoji{}, fmt.Errorf("%w: name: taken", chat.ErrConflict)
	case !errors.Is(err, chat.ErrNotFound):
		return CustomEmoji{}, err
	}
	if err := s.room(ctx, p.UserID, true); err != nil {
		return CustomEmoji{}, err
	}
	data, err := io.ReadAll(io.LimitReader(body, MaxSize+1))
	if err != nil {
		return CustomEmoji{}, fmt.Errorf("read the image: %w", err)
	}
	e, err := s.keep(ctx, name, s.p.Detect(data), data, p.UserID, true)
	if err != nil {
		return CustomEmoji{}, err
	}
	s.record(ctx, p, audit.EmojiAdded, e)
	return e, nil
}

// keep checks an image and stores it with its row, within the caps as
// room; chat.ErrConflict when the name was taken meanwhile and ErrFull
// when the caps were reached meanwhile, with the blobs taken back.
func (s *Service) keep(ctx context.Context, name, contentType string, data []byte, by uuid.UUID, perPerson bool) (CustomEmoji, error) {
	if len(data) > MaxSize {
		return CustomEmoji{}, fmt.Errorf("%w: at most %d KiB", chat.ErrTooLarge, MaxSize>>10)
	}
	img, err := checkEmojiImage(data, contentType)
	if err != nil {
		return CustomEmoji{}, err
	}
	e := CustomEmoji{ID: uuid.NewV7(), Name: name, ContentType: img.contentType, Animated: img.animated, CreatedBy: by, CreatedAt: s.p.Now()}
	if err := s.p.Chat.Uploading(ctx, by, func() error { return s.storeImages(ctx, e, data, img.still) }); err != nil {
		return CustomEmoji{}, err
	}
	if err := s.p.Store.Insert(ctx, e, s.fits(perPerson)); err != nil {
		return CustomEmoji{}, errors.Join(err, s.deleteBlobs(ctx, e))
	}
	return e, nil
}

// storeImages writes the image and its still.
func (s *Service) storeImages(ctx context.Context, e CustomEmoji, data, still []byte) error {
	if err := s.p.Blobs.Put(ctx, e.BlobKey(false), bytes.NewReader(data), storage.ObjectMeta{ContentType: e.ContentType}); err != nil {
		return fmt.Errorf("store the image: %w", err)
	}
	if e.Animated {
		if err := s.p.Blobs.Put(ctx, e.BlobKey(true), bytes.NewReader(still), storage.ObjectMeta{ContentType: "image/png"}); err != nil {
			return errors.Join(fmt.Errorf("store the still: %w", err), s.deleteBlobs(ctx, e))
		}
	}
	return nil
}

// deleteBlobs removes an emoji's images, also once ctx ended.
func (s *Service) deleteBlobs(ctx context.Context, e CustomEmoji) error {
	ctx = context.WithoutCancel(ctx)
	err := s.p.Blobs.Delete(ctx, e.BlobKey(false))
	if e.Animated {
		err = errors.Join(err, s.p.Blobs.Delete(ctx, e.BlobKey(true)))
	}
	return err
}

// Delete removes a custom emoji and its images; whoever added it or an
// admin may. Messages and reactions keep its token, which shows as the
// name.
func (s *Service) Delete(ctx context.Context, name string) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	e, err := s.p.Store.ByName(ctx, name)
	if err != nil {
		return err
	}
	if p.Limited() || e.CreatedBy != p.UserID && !p.ActsAsAdmin() {
		return chat.ErrForbidden
	}
	if err := s.remove(ctx, []CustomEmoji{e}); err != nil {
		return err
	}
	s.record(ctx, p, audit.EmojiDeleted, e)
	return nil
}

// remove deletes the rows and then the images. The emoji are gone once
// committed; images left behind are only storage, which the purge removes
// on its next run.
func (s *Service) remove(ctx context.Context, list []CustomEmoji) error {
	ids := make([]uuid.UUID, len(list))
	for i, e := range list {
		ids[i] = e.ID
	}
	if _, err := s.p.Store.Delete(ctx, ids); err != nil {
		return err
	}
	for _, e := range list {
		if err := s.deleteBlobs(ctx, e); err != nil {
			s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "custom emoji images left for the purge",
				slog.String("emoji", e.ID.String()), slog.Any("error", err))
		}
	}
	return nil
}

// Image opens a custom emoji's image, or with still the first frame of an
// animated one, for everyone signed in, within one of chat's download
// slots. The caller closes it.
func (s *Service) Image(ctx context.Context, name string, still bool) (CustomEmoji, string, io.ReadCloser, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return CustomEmoji{}, "", nil, err
	}
	e, err := s.p.Store.ByName(ctx, name)
	if err != nil {
		return CustomEmoji{}, "", nil, err
	}
	body, err := s.p.Chat.OpenBlob(ctx, p.UserID, e.BlobKey(still))
	if err != nil {
		return CustomEmoji{}, "", nil, err
	}
	contentType := e.ContentType
	if still && e.Animated {
		contentType = "image/png"
	}
	return e, contentType, body, nil
}

func (s *Service) record(ctx context.Context, p identity.Principal, action audit.Action, e CustomEmoji) {
	if s.p.Audit != nil {
		s.p.Audit.Record(ctx, audit.Entry{Action: action, Target: "emoji/" + e.Name, Actor: p.UserID, KeyID: p.KeyID})
	}
}

// room refuses another custom emoji of by beyond the caps (fits) before
// its image is read and stored; the insert checks them again.
func (s *Service) room(ctx context.Context, by uuid.UUID, perPerson bool) error {
	all, err := s.p.Store.List(ctx)
	if err != nil {
		return err
	}
	return s.fits(perPerson)(len(all), countBy(all, by))
}

// fits refuses another custom emoji beyond the caps: the workspace's
// (Ports.Max) always, a person's own (Ports.MaxPerPerson) when
// perPerson; an import adds the workspace's under one account.
func (s *Service) fits(perPerson bool) func(total, byCreator int) error {
	return func(total, byCreator int) error {
		if total >= s.p.Max {
			return fmt.Errorf("%w: the workspace keeps at most %d custom emoji; delete one first", ErrFull, s.p.Max)
		}
		if perPerson && byCreator >= s.p.MaxPerPerson {
			return fmt.Errorf("%w: a person adds at most %d custom emoji; delete one first", ErrFull, s.p.MaxPerPerson)
		}
		return nil
	}
}

func countBy(all []CustomEmoji, by uuid.UUID) int {
	n := 0
	for _, e := range all {
		if e.CreatedBy == by {
			n++
		}
	}
	return n
}

// ErrFull refuses a custom emoji beyond a cap (room).
var ErrFull = fmt.Errorf("%w: custom emoji: full", chat.ErrConflict)
