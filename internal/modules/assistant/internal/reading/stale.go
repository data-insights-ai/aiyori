// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// ByID reads messages by their ids, as the caller may.
type ByID interface {
	MessagesByID(ctx context.Context, ids []uuid.UUID) (views []chat.MessageView, unavailable []uuid.UUID, err error)
}

// Gone is those of ids that the caller does not read any more, that are
// deleted or that unchanged refuses; a failed read counts all of them.
func Gone(ctx context.Context, chats ByID, ids []uuid.UUID, unchanged func(chat.MessageView) bool) map[uuid.UUID]bool {
	gone := map[uuid.UUID]bool{}
	for batch := range slices.Chunk(ids, chat.MaxMessagesByID) {
		views, _, err := chats.MessagesByID(ctx, batch)
		if err != nil {
			views = nil
		}
		kept := map[uuid.UUID]bool{}
		for _, v := range views {
			kept[v.ID] = !v.Deleted() && unchanged(v)
		}
		for _, id := range batch {
			if !kept[id] {
				gone[id] = true
			}
		}
	}
	return gone
}

// Stale is the messages of chunk gone, deleted or changed since they were
// read, by id: what a text written from them would still tell.
func Stale(ctx context.Context, chats ByID, chunk []runs.Line) map[string]bool {
	texts := make(map[uuid.UUID]string, len(chunk))
	ids := make([]uuid.UUID, len(chunk))
	for i, t := range chunk {
		ids[i] = idOf(t)
		texts[ids[i]] = t.Original
	}
	out := map[string]bool{}
	for id := range Gone(ctx, chats, ids, func(v chat.MessageView) bool { return v.Markdown == texts[v.ID] }) {
		out[id.String()] = true
	}
	return out
}
