// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importing

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
)

// Store is what an import changes in chat's database: chat's store,
// and where an import's history ends in a channel's list; chat's
// postgres store implements it.
type Store interface {
	chat.Store
	sidebar.Store
	files.UploadStore
	organizing.Store
	channels.Store
	// PutFirstVersion writes v as version 1, over the one there: an import
	// that runs again brings the mentions of a text stored before over.
	PutFirstVersion(ctx context.Context, v chat.Version) error
	acknowledging.Store
	// SetReadPosition sets a member's read position as given.
	SetReadPosition(ctx context.Context, channelID, userID, messageID uuid.UUID) error
	// NewestImportedBefore is the newest imported message before the id.
	NewestImportedBefore(ctx context.Context, channelID, before uuid.UUID) (uuid.UUID, bool, error)
	// FirstNotImportedAfter is the oldest message after the id that no
	// import brought, deleted ones aside.
	FirstNotImportedAfter(ctx context.Context, channelID, after uuid.UUID) (uuid.UUID, bool, error)
}

// FinishImport moves every member's read position in the channels over
// the imported history after it, so that history counts as read: to the
// newest imported message up to now, and never past a message no import
// brought, which stays unread in a conversation or channel used before.
// Then it tells the members and readers to refetch.
func (s *Service) FinishImport(ctx context.Context, channelIDs []uuid.UUID) error {
	for _, id := range channelIDs {
		if err := s.finishImported(ctx, id); err != nil {
			return fmt.Errorf("finish channel %s: %w", id, err)
		}
	}
	return nil
}

func (s *Service) finishImported(ctx context.Context, id uuid.UUID) error {
	now := idAfter(s.k.Now())
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		members, err := tx.MembersOfChannel(ctx, id)
		if err != nil {
			return err
		}
		for _, m := range members {
			to, ok, err := importedReadTo(ctx, tx, id, m.LastReadID, now)
			if err != nil {
				return err
			}
			if ok {
				if err := tx.SetReadPosition(ctx, id, m.UserID, to); err != nil {
					return err
				}
			}
		}
		events.ToMembers(members)
		events.Add(chat.ChannelEvent(chat.MessagesImported, id))
		return nil
	})
}

// importedReadTo is where a read position at from moves: the newest
// imported message before the first one no import brought, and before
// limit; false when that is not after from.
func importedReadTo(ctx context.Context, tx Store, channelID, from, limit uuid.UUID) (uuid.UUID, bool, error) {
	other, ok, err := tx.FirstNotImportedAfter(ctx, channelID, from)
	if err != nil {
		return uuid.UUID{}, false, err
	}
	if ok && other.Compare(limit) < 0 {
		limit = other
	}
	to, ok, err := tx.NewestImportedBefore(ctx, channelID, limit)
	if err != nil || !ok || to.Compare(from) <= 0 {
		return uuid.UUID{}, false, err
	}
	return to, true, nil
}

// idAfter is the least UUIDv7 of the millisecond after t: every message
// id made up to t sorts before it.
func idAfter(t time.Time) uuid.UUID {
	var id uuid.UUID
	binary.BigEndian.PutUint64(id[:8], uint64(t.UnixMilli()+1)<<16)
	return id
}
