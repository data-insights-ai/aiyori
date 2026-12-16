// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// readBoundFiles: an invocation's bounds keep only the files of messages
// its grant reads, in the query, for each kind of bound.
func readBoundFiles(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPrivate, "bounded", ada, 1)
	root, alone := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2)
	reply, late := post(t, s, c.ID, ada, root.ID, 3), post(t, s, c.ID, ada, root.ID, 3)
	of := map[uuid.UUID]uuid.UUID{}
	for i, m := range []chat.Message{root, alone, reply, late} {
		f := upload(t, s, c.ID, ada, string(rune('a'+i))+".txt", "text/plain", 1, 4)
		attach(t, s, f, m.ID)
		of[m.ID] = f.ID
	}
	filesOf := func(ids ...uuid.UUID) []uuid.UUID {
		out := make([]uuid.UUID, len(ids))
		for i, id := range ids {
			out[i] = of[id]
		}
		return out
	}
	for name, b := range map[string]struct {
		within chat.ReadBounds
		want   []uuid.UUID
	}{
		"none":           {chat.ReadBounds{}, nil},
		"one message":    {chat.ReadBounds{Messages: []uuid.UUID{alone.ID}}, filesOf(alone.ID)},
		"up to a reply":  {chat.ReadBounds{UpTo: reply.ID}, filesOf(root.ID, alone.ID, reply.ID)},
		"a thread to it": {chat.ReadBounds{Threads: []chat.ThreadBound{{Root: root.ID, UpTo: reply.ID}}}, filesOf(root.ID, reply.ID)},
	} {
		got := attachmentIDs(must(s.FilesOfChannel(ctx, c.ID, files.FileListing{Sort: files.SortByName, Limit: 10, Within: &b.within}))(t))
		if !slices.Equal(got, b.want) {
			t.Errorf("%s: %v, want %v", name, got, b.want)
		}
	}
}
