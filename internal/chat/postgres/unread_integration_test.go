// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
)

// A channel's entry in a member's list says whether something is unread
// and reads one message at most for it; only a direct conversation counts
// its unread messages, up to 100 (listEntryReads counts what that reads).
func TestAChannelSaysWhetherAndADirectConversationCountsHowMany(t *testing.T) {
	p := newPositions(t)
	direct, err := p.rooms.OpenDirect(p.asAda, []uuid.UUID{p.bob})
	if err != nil {
		t.Fatal(err)
	}
	for range 120 {
		p.post(p.asAda, "in the channel")
		if _, err := p.posts.Post(p.asAda, direct.ID, chat.NewMessage{Markdown: "to bob"}); err != nil {
			t.Fatal(err)
		}
	}
	channel, channelRows := listEntryReads(t, p, p.channel)
	if !channel.UnreadChannel || channel.UnreadCount != 0 || channelRows > 10 {
		t.Errorf("the channel: unread %v, count %d, %d messages read; want unread, no count, a few", channel.UnreadChannel, channel.UnreadCount, channelRows)
	}
	dm, dmRows := listEntryReads(t, p, direct.ID)
	if dm.UnreadChannel || dm.UnreadCount != 100 || dmRows < 100 {
		t.Errorf("the direct conversation: unread flag %v, count %d, %d messages read; want the count, 100", dm.UnreadChannel, dm.UnreadCount, dmRows)
	}
	t.Logf("messages read for the list entry: channel %d, direct conversation %d", channelRows, dmRows)
	if channel.LastMsgSeq <= channel.ReadSeq || channel.Seq < channel.LastMsgSeq {
		t.Errorf("the channel's head: %+v", channel)
	}
}

// listEntryReads reads bob's list entry of one conversation and how many
// messages PostgreSQL read for it in the transaction: index entries and
// table rows, with index scans, as on a large table.
func listEntryReads(t *testing.T, p *positions, channel uuid.UUID) (gen.ChannelsOfUserRow, int64) {
	t.Helper()
	tx, err := p.pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context()) //nolint:errcheck // read only
	if _, err := tx.Exec(t.Context(), `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	// An index scan counts what it reads on the index, a sequential one on
	// the table.
	const rowsRead = `SELECT pg_stat_get_xact_tuples_returned('chat.messages'::regclass) + coalesce(sum(pg_stat_get_xact_tuples_returned(indexrelid)), 0)::bigint
		FROM pg_index WHERE indrelid = 'chat.messages'::regclass`
	var before, after int64
	if err := tx.QueryRow(t.Context(), rowsRead).Scan(&before); err != nil {
		t.Fatal(err)
	}
	rows, err := gen.New(tx).ChannelsOfUser(t.Context(), gen.ChannelsOfUserParams{UserID: p.bob, Reach: []uuid.UUID{channel}, PublicReads: true, RowLimit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("bob's list: %+v, %v", rows, err)
	}
	if err := tx.QueryRow(t.Context(), rowsRead).Scan(&after); err != nil {
		t.Fatal(err)
	}
	return rows[0], after - before
}
