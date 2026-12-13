// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sidebar

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Favor adds conversations to a person's favorites, after those there,
// in tx, as an import brings another chat's favorites over. A
// conversation the person placed anywhere already stays where it is, so
// their own arrangement wins and a run again adds nothing; their devices
// hear sidebar.changed when it changed. It checks no caller: the import
// does.
func Favor(ctx context.Context, tx Store, events *chat.Events, now time.Time, userID uuid.UUID, ids []uuid.UUID) error {
	sb, err := tx.Sidebar(ctx, userID)
	var was *time.Time
	switch {
	case errors.Is(err, chat.ErrNotFound):
		sb = Sidebar{UserID: userID, Sections: DefaultSections()}
	case err != nil:
		return err
	default:
		stored := sb.UpdatedAt
		was = &stored
	}
	fav := slices.IndexFunc(sb.Sections, func(s Section) bool { return s.Kind == SectionFavorites })
	if fav < 0 {
		return nil
	}
	added := false
	for _, id := range ids {
		if !slices.ContainsFunc(sb.Sections, func(s Section) bool { return slices.Contains(s.ChannelIDs, id) }) {
			sb.Sections[fav].ChannelIDs = append(sb.Sections[fav].ChannelIDs, id)
			added = true
		}
	}
	if !added {
		return nil
	}
	sb.UpdatedAt = nextVersion(now, was)
	stored, err := tx.SetSidebar(ctx, sb, was)
	if err != nil {
		return err
	}
	if !stored {
		return chat.ErrConflict
	}
	events.Add(chat.Event{Type: chat.SidebarChanged, Topic: chat.UserTopic(userID)})
	return nil
}
