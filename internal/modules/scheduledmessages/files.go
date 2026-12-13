// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A scheduled message's files are the author's uploads, which chat keeps
// from its purge of uploads until the send time (Uploads). An upload two
// messages hold goes with the first that is sent; the other then fails
// as files_unavailable, and a new time sends its text without it.

// keep keeps a message's files from chat's purge until sendAt.
func (s *Service) keep(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID, sendAt time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	return s.uploads.KeepUploads(ctx, channelID, ids, sendAt)
}

// keepAvailable keeps those of m's files that are still free uploads
// until m.SendAt and returns them: a file deleted, purged or sent with
// another message is dropped, so the text can still go out.
func (s *Service) keepAvailable(ctx context.Context, m Scheduled) ([]uuid.UUID, error) {
	kept := make([]uuid.UUID, 0, len(m.AttachmentIDs))
	for _, id := range m.AttachmentIDs {
		err := s.keep(ctx, m.ChannelID, []uuid.UUID{id}, m.SendAt)
		switch {
		case errors.Is(err, chat.ErrUploadUnavailable):
		case err != nil:
			return nil, err
		default:
			kept = append(kept, id)
		}
	}
	return kept, nil
}

// release gives ids back to chat's purge of uploads, but those another of
// the person's messages still holds.
func (s *Service) release(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	others, err := s.store.AllOf(ctx, userID)
	if err != nil {
		return err
	}
	free := slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool {
		return slices.ContainsFunc(others, func(m Scheduled) bool { return slices.Contains(m.AttachmentIDs, id) })
	})
	if len(free) == 0 {
		return nil
	}
	return s.uploads.ReleaseUploads(ctx, free)
}
