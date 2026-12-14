// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Discard marks a failed or removed upload deleted; the purge removes it.
func (s *Service) Discard(ctx context.Context, id uuid.UUID) error {
	return s.store.MarkAttachmentDeleted(context.WithoutCancel(ctx), id, s.k.Now())
}

// Attach gives a message the caller's uploads to its channel, inside the
// transaction that posts or edits it, and returns all its files.
func Attach(ctx context.Context, tx chat.Store, a chat.Access, messageID uuid.UUID, ids []uuid.UUID) ([]chat.Attachment, error) {
	held, err := tx.AttachmentsOfMessages(ctx, a.Channel.ID, []uuid.UUID{messageID})
	if err != nil {
		return nil, err
	}
	all := held[messageID]
	if err := checkIDs(a, len(all), ids); err != nil {
		return nil, err
	}
	for _, id := range ids {
		att, err := tx.AttachmentForUpdate(ctx, id)
		if err := free(a, id, att, err); err != nil {
			return nil, err
		}
		if err := tx.AttachToMessage(ctx, id, messageID); err != nil {
			return nil, err
		}
		att.MessageID = messageID
		all = append(all, att)
	}
	slices.SortFunc(all, func(x, y chat.Attachment) int { return x.ID.Compare(y.ID) })
	return all, nil
}

// KeepUploads keeps the caller's free uploads to a channel from the purge
// until a scheduled message that holds them is sent: the purge then
// counts their age from until, not from their upload. A later until
// moves it on, an earlier one does not shorten it.
func (s *Service) KeepUploads(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID, until time.Time) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err == nil {
		a, err = s.k.WithFileLimit(ctx, a)
	}
	if err != nil {
		return err
	}
	if err := checkIDs(a, 0, ids); err != nil {
		return err
	}
	for _, id := range ids {
		att, err := s.store.AttachmentByID(ctx, id)
		if err := free(a, id, att, err); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if err := s.store.KeepUpload(ctx, id, until); errors.Is(err, chat.ErrNotFound) {
			return unavailable(id)
		} else if err != nil {
			return err
		}
	}
	return nil
}

// ReleaseUploads gives the caller's uploads that a scheduled message no
// longer holds (canceled, or never stored) back to the purge's own time:
// a day after their upload. Another's, an attached or a deleted upload
// stays as it is.
func (s *Service) ReleaseUploads(ctx context.Context, ids []uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.store.ReleaseUpload(ctx, id, p.UserID); err != nil {
			return err
		}
	}
	return nil
}

// checkIDs checks ids to add to a message that holds held files.
func checkIDs(a chat.Access, held int, ids []uuid.UUID) error {
	if held+len(ids) > a.MaxFiles() {
		return fmt.Errorf("%w: attachmentIds: at most %d files per message", chat.ErrInvalidInput, a.MaxFiles())
	}
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			return fmt.Errorf("%w: attachmentIds: %s is listed twice", chat.ErrInvalidInput, id)
		}
	}
	return nil
}

// free checks that att, read for id with err, is an upload of the caller
// to the channel of a that no message holds, stored to its end: one
// still being stored is no file to show yet. One waiting for the malware
// scanner may go with a message, whose readers see it being checked and
// download it once it is clean; one the scanner blocked may not.
func free(a chat.Access, id uuid.UUID, att chat.Attachment, err error) error {
	if err != nil && !errors.Is(err, chat.ErrNotFound) {
		return err
	}
	if err != nil || att.DeletedAt != nil || att.Attached() || att.UploaderID != a.Caller.UserID || att.ChannelID != a.Channel.ID {
		return unavailable(id)
	}
	switch {
	case att.State == chat.AttachmentBlocked:
		return fmt.Errorf("%w: attachmentIds: the malware scanner blocked %s", chat.ErrUploadUnavailable, id)
	case att.State == chat.AttachmentScanning && att.Scan != chat.ScanPending:
		return fmt.Errorf("%w: attachmentIds: %s is still being stored", chat.ErrUploadUnavailable, id)
	}
	return nil
}

func unavailable(id uuid.UUID) error {
	return fmt.Errorf("%w: attachmentIds: %s is no upload of yours to this channel that is still free", chat.ErrUploadUnavailable, id)
}
