// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
)

// settled says whether a cursor is past the transaction that last moved
// the conversation's head, so a sync from it repeats nothing of it. The
// cursor is the oldest transaction running in the whole cluster: another
// database's test that holds one open keeps it back, and the change then
// repeats, as it should. A test asserts that nothing comes only once its
// cursor is settled, and otherwise that what comes is the change again.
func (p *positions) settled(cursor string) bool {
	p.t.Helper()
	parts := strings.Split(cursor, ".")
	xmin, err := strconv.ParseUint(parts[len(parts)-2], 10, 64)
	if err != nil {
		p.t.Fatalf("cursor %q: %v", cursor, err)
	}
	var head uint64
	err = p.pool.Pool().QueryRow(context.Background(), `SELECT xid::text::bigint FROM chat.channel_heads WHERE channel_id = $1`, p.channel).Scan(&head)
	if err != nil {
		p.t.Fatal(err)
	}
	return xmin > head
}

// nothingNew checks a sync that may only repeat the conversation: empty
// once the cursor is settled, else at most this conversation again.
func (p *positions) nothingNew(what, cursor string, got changes.Synced) {
	p.t.Helper()
	if p.settled(cursor) {
		if len(got.Channels) != 0 || len(got.Personal) != 0 {
			p.t.Errorf("%s: %+v, want nothing", what, got)
		}
		return
	}
	for _, c := range got.Channels {
		if c.ChannelID != p.channel {
			p.t.Errorf("%s: %+v, want at most the conversation again", what, got)
		}
	}
}

// mentioned says whether got tells of the mention in message, in the
// conversation.
func (p *positions) mentioned(got changes.Synced, message uuid.UUID) bool {
	return slices.ContainsFunc(got.Personal, func(c changes.Personal) bool {
		return c.Kind == chat.MentionAdded && c.MessageID == message && c.ChannelID == p.channel
	})
}

// Sync against the real schema: a cursor is the oldest transaction still
// running, so what a transaction open at the cursor commits later is not
// missed, and is repeated only while that transaction runs.
func TestSyncMissesNothingATransactionHeldBack(t *testing.T) {
	p := newPositions(t)
	ctx := context.Background()
	first, err := p.lists.Sync(p.asAda, "")
	if err != nil || !first.Reset || len(first.Channels) != 1 || first.Channels[0].ChannelID != p.channel {
		t.Fatalf("the first sync: %+v, %v", first, err)
	}
	quiet, err := p.lists.Sync(p.asAda, first.Cursor)
	if err != nil || quiet.Reset {
		t.Fatalf("nothing happened: %+v, %v", quiet, err)
	}
	p.nothingNew("nothing happened", first.Cursor, quiet)

	// A transaction that has a number and stays open holds the cursor back.
	open, err := p.pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Rollback(ctx) //nolint:errcheck // rolled back below
	if _, err := open.Exec(ctx, `SELECT pg_current_xact_id()`); err != nil {
		t.Fatal(err)
	}
	held, _ := p.lists.Sync(p.asAda, first.Cursor)
	m := p.post(p.asBob, "<@"+p.ada.String()+"> look")
	got, err := p.lists.Sync(p.asAda, held.Cursor)
	// Another database's transaction may hold the cursor further back, so
	// changes from before it may repeat; the message's must be there.
	if err != nil || got.Reset || len(got.Channels) != 1 || !p.mentioned(got, m.ID) {
		t.Fatalf("after a message: %+v, %v", got, err)
	}
	if c := got.Channels[0]; c.Seq != p.seqOf(m) || c.LastMsgSeq != c.Seq || c.ReadSeq >= c.LastMsgSeq {
		t.Errorf("the head: %+v, the message is at %d", c, p.seqOf(m))
	}
	// While it runs the next cursor is no further, so the change repeats.
	if again, _ := p.lists.Sync(p.asAda, got.Cursor); len(again.Channels) != 1 || !p.mentioned(again, m.ID) {
		t.Errorf("while the transaction runs: %+v, want the change again", again)
	}
	if err := open.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	after, _ := p.lists.Sync(p.asAda, got.Cursor)
	rest, _ := p.lists.Sync(p.asAda, after.Cursor)
	p.nothingNew("once it ended", after.Cursor, rest)
	// Bob is told nothing of ada's mention. A cursor another database's
	// transaction held back may repeat his own changes from before it.
	theirs, _ := p.lists.Sync(p.asBob, first.Cursor)
	if len(theirs.Channels) != 1 || theirs.Channels[0].ChannelID != p.channel {
		t.Errorf("bob: %+v, want the conversation", theirs)
	}
	for _, c := range theirs.Personal {
		if c.Kind == chat.MentionAdded {
			t.Errorf("bob was told ada's mention: %+v", c)
		}
	}
}
