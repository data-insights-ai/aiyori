// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"encoding/json/v2"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// positions is a public channel of ada's on the real schema, as the app
// login, with one message from before bob joined it (ADR 0032).
type positions struct {
	t            *testing.T
	pool         *pgxbackend.Pool
	name         string // the database, for another login's pool
	ada, bob     uuid.UUID
	carol, dave  uuid.UUID // accounts that are in no conversation yet
	asAda, asBob context.Context
	channel      uuid.UUID
	old          chat.MessageView
	posts        *messages.Service
	rooms        *channels.Service
	lists        *changes.Service
	store        *postgres.Store
	reads        *reading.Service
}

func newPositions(t *testing.T) *positions {
	t.Helper()
	pool, name := testdb.New(t)
	p := &positions{t: t, pool: pool, name: name, ada: uuid.NewV7(), bob: uuid.NewV7(), carol: uuid.NewV7(), dave: uuid.NewV7()}
	start := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	var ticks atomic.Int64 // posts at the same moment read the clock together
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{p.ada: true, p.bob: true, p.carol: true, p.dave: true}, membackend.New(),
		chat.WithClock(func() time.Time { return start.Add(time.Duration(ticks.Add(1)) * time.Second) }))
	rooms := channels.New(service, store)
	p.rooms = rooms
	p.posts, p.lists, p.reads, p.store = messages.New(service, store), changes.New(service, store), reading.New(service, store), store
	p.asAda = identity.WithPrincipal(context.Background(), identity.Principal{UserID: p.ada, Role: identity.RoleMember})
	p.asBob = identity.WithPrincipal(context.Background(), identity.Principal{UserID: p.bob, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(p.asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	p.channel = c.ID
	p.old = p.post(p.asAda, "before bob")
	if _, err := rooms.Join(p.asBob, c.ID); err != nil {
		t.Fatal(err)
	}
	return p
}

// number reads one position by query, with the channel as $1.
func (p *positions) number(query string, args ...any) (n int64) {
	p.t.Helper()
	if err := p.pool.Pool().QueryRow(context.Background(), query, append([]any{p.channel}, args...)...).Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

func (p *positions) head(column string) int64 {
	p.t.Helper()
	return p.number(`SELECT ` + column + ` FROM chat.channel_heads WHERE channel_id = $1`)
}

func (p *positions) readSeq(user uuid.UUID) int64 {
	p.t.Helper()
	return p.number(`SELECT read_seq FROM chat.members WHERE channel_id = $1 AND user_id = $2`, user)
}

func (p *positions) seqOf(m chat.MessageView) int64 {
	p.t.Helper()
	return p.number(`SELECT seq FROM chat.messages WHERE channel_id = $1 AND id = $2`, m.ID)
}

func (p *positions) post(as context.Context, text string) chat.MessageView {
	p.t.Helper()
	m, err := p.posts.Post(as, p.channel, chat.NewMessage{Markdown: text})
	if err != nil {
		p.t.Fatal(err)
	}
	return m
}

// The head says what can be unread, what mentions the whole channel and
// when its members last changed; an edit moves only the position.
func TestAConversationsHeadFollowsItsChanges(t *testing.T) {
	p := newPositions(t)
	// A new member has read what there was, and their joining changed the members.
	if got := p.readSeq(p.bob); got != p.seqOf(p.old) || p.head("last_meta_seq") != got+1 {
		t.Errorf("bob joins at position %d and the members changed at %d; the message before is at %d", got, p.head("last_meta_seq"), p.seqOf(p.old))
	}
	first, second := p.post(p.asAda, "one"), p.post(p.asAda, "two")
	seq := p.head("seq")
	if seq != p.seqOf(second) || p.head("last_msg_seq") != seq || p.head("last_broadcast_seq") != 0 || p.seqOf(first) != seq-1 {
		t.Errorf("head %d, last message %d, broadcast %d; the messages are at %d and %d",
			seq, p.head("last_msg_seq"), p.head("last_broadcast_seq"), p.seqOf(first), p.seqOf(second))
	}
	if _, err := p.posts.Edit(p.asAda, second.ID, new("two!")); err != nil {
		t.Fatal(err)
	}
	if p.head("seq") != seq+1 || p.head("last_msg_seq") != seq {
		t.Errorf("after an edit: head %d, last message %d, want %d and %d", p.head("seq"), p.head("last_msg_seq"), seq+1, seq)
	}
	shout := p.post(p.asAda, "<@channel> all hands")
	if at := p.seqOf(shout); p.head("last_broadcast_seq") != at || p.head("last_msg_seq") != at {
		t.Errorf("after a broadcast: last message %d, broadcast %d, want both %d", p.head("last_msg_seq"), p.head("last_broadcast_seq"), at)
	}
}

// A member's read position follows as a position: the message's while
// others wrote after it, the conversation's at its end, and back when
// they mark a message unread; an author reads their own message.
func TestAReadPositionIsAPositionOfTheConversation(t *testing.T) {
	p := newPositions(t)
	first, second := p.post(p.asAda, "one"), p.post(p.asAda, "two")
	// Ada had read everything, so her own messages left her nothing unread.
	if got := p.readSeq(p.ada); got != p.seqOf(second) {
		t.Errorf("ada, who wrote the newest message, has read to %d, want %d", got, p.seqOf(second))
	}
	// Bob has not read them: his own message does not read them for him.
	before := p.readSeq(p.bob)
	own := p.post(p.asBob, "from bob")
	if got := p.readSeq(p.bob); got != before || got >= p.seqOf(first) {
		t.Errorf("bob posted with something unread and moved from %d to %d", before, got)
	}
	if err := p.reads.MarkRead(p.asBob, p.channel, first.ID); err != nil {
		t.Fatal(err)
	}
	if got := p.readSeq(p.bob); got != p.seqOf(first) {
		t.Errorf("bob read to %d, want the first message's %d, as ada wrote after it", got, p.seqOf(first))
	}
	// Nothing from others is shown after the second: the conversation's
	// position, past his own message and an edit.
	if _, err := p.posts.Edit(p.asAda, first.ID, new("one!")); err != nil {
		t.Fatal(err)
	}
	if err := p.reads.MarkRead(p.asBob, p.channel, second.ID); err != nil {
		t.Fatal(err)
	}
	if got := p.readSeq(p.bob); got != p.head("seq") || got <= p.seqOf(own) {
		t.Errorf("bob read to %d, want the head %d", got, p.head("seq"))
	}
	if err := p.reads.MarkUnread(p.asBob, second.ID); err != nil {
		t.Fatal(err)
	}
	if got := p.readSeq(p.bob); got != p.seqOf(first) || got >= p.head("last_msg_seq") {
		t.Errorf("after marking the second unread bob is at %d, want %d", got, p.seqOf(first))
	}
}

// Posts at the same moment queue for the head: no number twice, none
// left out, and the changes list them all.
func TestPositionsHaveNoGapUnderWritersAtOnce(t *testing.T) {
	p := newPositions(t)
	before := p.head("seq")
	// The head is held while the writers start, so every one of them has
	// inserted its message and waits for its position.
	const writers = 4
	holder := p.hold(`SELECT 1 FROM chat.channel_heads WHERE channel_id = $1 FOR UPDATE`)
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			if _, err := p.posts.Post(p.asAda, p.channel, chat.NewMessage{Markdown: "at once"}); err != nil {
				t.Error(err)
			}
		})
	}
	testdb.AwaitLockWait(t, p.pool, writers)
	if err := holder.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	changes, err := p.lists.Of(p.asBob, p.channel, before, 0)
	if err != nil || changes.Reset || len(changes.Items) != writers || changes.Seq != before+writers {
		t.Fatalf("changes after %d: %d items, head %d, reset %v, %v", before, len(changes.Items), changes.Seq, changes.Reset, err)
	}
	for i, item := range changes.Items {
		if item.Seq != before+int64(i)+1 || item.Kind != chat.MessagePosted || p.seqOf(chat.MessageView{ID: item.MessageID}) != item.Seq {
			t.Errorf("change %d: %+v", i, item)
		}
	}
	if past, err := p.lists.Of(p.asBob, p.channel, changes.Seq+1, 0); err != nil || !past.Reset {
		t.Errorf("past the head: %+v, %v", past, err)
	}
}

// The prune deletes old changes, after which a reader from before them is
// reset, and an erased
// person's changes go with them.
func TestChangesArePrunedAndErased(t *testing.T) {
	p := newPositions(t)
	ctx := context.Background()
	p.post(p.asBob, "<@"+p.ada.String()+"> one")
	head := p.head("seq")
	if n, err := p.store.PruneChanges(ctx, time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("pruning what is older than an hour: %d, %v, want nothing", n, err)
	}
	if kept := p.number(`SELECT count(*) FROM chat.user_changes WHERE channel_id = $1 AND user_id = $2`, p.ada); kept == 0 {
		t.Fatal("ada was told nothing")
	}
	if err := p.store.ErasePersonal(ctx, p.ada, nil); err != nil {
		t.Fatal(err)
	}
	if kept := p.number(`SELECT count(*) FROM chat.user_changes WHERE channel_id = $1 AND user_id = $2`, p.ada); kept != 0 {
		t.Errorf("%d of the erased person's changes are left", kept)
	}
	n, err := p.store.PruneChanges(ctx, time.Now().Add(time.Hour))
	if err != nil || int64(n) < head {
		t.Fatalf("pruning everything: %d, %v, want at least the conversation's %d", n, err, head)
	}
	if p.head("seq") != head {
		t.Errorf("the prune moved the head to %d, want %d", p.head("seq"), head)
	}
	if got, err := p.lists.Of(p.asBob, p.channel, head-1, 0); err != nil || !got.Reset || got.Seq != head {
		t.Errorf("from before what is kept: %+v, %v, want a reset", got, err)
	}
	if got, err := p.lists.Of(p.asBob, p.channel, head, 0); err != nil || got.Reset {
		t.Errorf("at the head: %+v, %v", got, err)
	}
}

// hold opens a transaction that runs query, with the channel as $1, and
// keeps what it locked until the test commits it or ends.
func (p *positions) hold(query string, args ...any) pgx.Tx {
	p.t.Helper()
	ctx := context.Background()
	tx, err := p.pool.Pool().Begin(ctx)
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { _ = tx.Rollback(ctx) })
	if _, err := tx.Exec(ctx, query, append([]any{p.channel}, args...)...); err != nil {
		p.t.Fatal(err)
	}
	return tx
}

// A reader that asks from before the oldest kept change is reset, whatever
// was pruned and whenever: the head and the changes are one read, and the
// prune locks no head, so no post waits for it.
func TestAPruneLeavesNoHiddenGapAndLocksNoHead(t *testing.T) {
	p := newPositions(t)
	ctx := context.Background()
	for range 4 {
		p.post(p.asAda, "one more")
	}
	head := p.head("seq")
	// The first changes are old: another login dates them back, as the
	// app may not.
	owner := testdb.Pool(t, p.name, "postgres")
	_, err := owner.Pool().Exec(ctx, `UPDATE chat.channel_changes SET created_at = now() - interval '40 days'
		WHERE channel_id = $1 AND seq <= $2`, p.channel, head-2)
	if err != nil {
		t.Fatal(err)
	}
	// A transaction holds the head, as a post does until it commits.
	holder := p.hold(`SELECT 1 FROM chat.channel_heads WHERE channel_id = $1 FOR UPDATE`)
	n, err := p.store.PruneChanges(ctx, time.Now().Add(-30*24*time.Hour))
	if err != nil || int64(n) != head-2 {
		t.Fatalf("the prune beside a held head: %d, %v, want the %d old changes", n, err, head-2)
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for since, want := range map[int64]bool{0: true, head - 3: true, head - 2: false, head - 1: false, head: false, head + 1: true} {
		got, err := p.lists.Of(p.asBob, p.channel, since, 0)
		if err != nil || got.Reset != want || got.Seq != head {
			t.Errorf("from %d of %d: reset %v at %d, %v, want reset %v", since, head, got.Reset, got.Seq, err, want)
		}
		if !want && (int64(len(got.Items)) != head-since || len(got.Items) > 0 && (got.Items[0].Seq != since+1 || got.Items[len(got.Items)-1].Seq != head)) {
			t.Errorf("from %d of %d: %+v, want every change after it", since, head, got.Items)
		}
	}
	// A hole between two kept changes, which a prune in batches of no order
	// can leave: a reader from before it is reset, one from behind it is not.
	if _, err := owner.Pool().Exec(ctx, `DELETE FROM chat.channel_changes WHERE channel_id = $1 AND seq = $2`, p.channel, head-1); err != nil {
		t.Fatal(err)
	}
	if got, err := p.lists.Of(p.asBob, p.channel, head-2, 0); err != nil || !got.Reset || len(got.Items) != 0 {
		t.Errorf("across a hole: %+v, %v, want a reset", got, err)
	}
	if got, err := p.lists.Of(p.asBob, p.channel, head-1, 0); err != nil || got.Reset || len(got.Items) != 1 {
		t.Errorf("from behind the hole: %+v, %v, want the last change", got, err)
	}
}

// A post holds its author's member row before it takes the conversation's
// head, the order a removal and an erasure take them in: a post behind
// one of those waits with nothing taken, so the two cannot wait for each
// other, and the author's read position always follows their post.
func TestAPostTakesItsAuthorsMemberRowBeforeTheHead(t *testing.T) {
	p := newPositions(t)
	ctx := context.Background()
	// As an erasure: the member's row first.
	erasure := p.hold(`UPDATE chat.members SET role = 'owner' WHERE channel_id = $1 AND user_id = $2`, p.ada)
	posted := make(chan chat.MessageView, 1)
	go func() { posted <- p.post(p.asAda, "while my membership is held") }()
	testdb.AwaitLockWait(t, p.pool, 1)
	// Then the head: the post has not taken it, so the erasure gets it at
	// once instead of waiting for the post that waits for it.
	if _, err := erasure.Exec(ctx, `SELECT 1 FROM chat.channel_heads WHERE channel_id = $1 FOR UPDATE NOWAIT`, p.channel); err != nil {
		t.Fatalf("the head was taken while the post waited for the member's row: %v", err)
	}
	if err := erasure.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	m := <-posted
	if got := p.readSeq(p.ada); got != p.seqOf(m) || got != p.head("last_msg_seq") {
		t.Errorf("ada, who had read everything, is at %d after her post at %d", got, p.seqOf(m))
	}
	// And again, one after the other: it follows every time.
	for range 3 {
		if next := p.post(p.asAda, "again"); p.readSeq(p.ada) != p.seqOf(next) {
			t.Fatalf("ada is at %d after her post at %d", p.readSeq(p.ada), p.seqOf(next))
		}
	}
}

// A cursor is of this database in this cluster: the same epoch row in
// another cluster, as after a dump was restored there, is another
// database, whose transaction numbers started anew.
func TestACursorOfAnotherClusterResets(t *testing.T) {
	p := newPositions(t)
	first, err := p.lists.Sync(p.asAda, "")
	if err != nil {
		t.Fatal(err)
	}
	var cluster string
	if err := p.pool.Pool().QueryRow(context.Background(), `SELECT system_identifier::text FROM pg_control_system()`).Scan(&cluster); err != nil {
		t.Fatal(err)
	}
	epoch, rest, _ := strings.Cut(first.Cursor, ".")
	if !strings.HasSuffix(epoch, "-"+cluster) {
		t.Fatalf("the cursor %q does not name the cluster %s", first.Cursor, cluster)
	}
	if same, _ := p.lists.Sync(p.asAda, first.Cursor); same.Reset {
		t.Error("the database's own cursor was reset")
	}
	restored := strings.TrimSuffix(epoch, cluster) + "1." + rest
	if got, _ := p.lists.Sync(p.asAda, restored); !got.Reset {
		t.Errorf("a cursor with the same epoch row from another cluster was continued: %+v", got)
	}
}

// lastEntry is the newest outbox message on the channel's topic: its
// payload and headers.
func (p *positions) lastEntry() (payload, headers string) {
	p.t.Helper()
	err := p.pool.Pool().QueryRow(context.Background(),
		`SELECT payload::text, coalesce(headers::text, '') FROM outbox.outbox_entries WHERE routing_key = $1 ORDER BY created_at DESC, id DESC LIMIT 1`,
		chat.ChannelTopic(p.channel)).Scan(&payload, &headers)
	if err != nil {
		p.t.Fatal(err)
	}
	return payload, headers
}

// A change's outbox message says who beyond the conversation's topic is
// told of it: the members, with how the conversation stands, when what a
// list shows of it changed; nobody for a reaction-like change.
func TestAChangesOutboxMessageSaysWhoIsTold(t *testing.T) {
	p := newPositions(t)
	m := p.post(p.asAda, "<@channel> all hands")
	payload, headers := p.lastEntry()
	told, err := changes.ParseHeaders(headersOf(t, headers))
	seq := p.seqOf(m)
	want := chat.Advance{Seq: seq, LastMsgSeq: seq, LastBroadcastSeq: seq, LastMetaSeq: p.head("last_meta_seq")}
	if err != nil || !told.Members || told.Advance != want || told.Thread != (uuid.UUID{}) {
		t.Errorf("a message told %+v, %v, want the members at %+v (headers %s)", told, err, want, headers)
	}
	if !strings.Contains(payload, `"seq": `+strconv.FormatInt(seq, 10)+`,`) {
		t.Errorf("the payload %s carries no position %d", payload, seq)
	}
	if _, err := p.posts.Edit(p.asAda, m.ID, new("all hands, again")); err != nil {
		t.Fatal(err)
	}
	if _, headers := p.lastEntry(); headers != "" && headers != "{}" && headers != "null" {
		t.Errorf("an edit told someone beyond the conversation: %s", headers)
	}
	reply, err := p.posts.Post(p.asBob, p.channel, chat.NewMessage{Markdown: "in the thread", ThreadRootID: m.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, headers = p.lastEntry()
	if told, err := changes.ParseHeaders(headersOf(t, headers)); err != nil || told.Members || told.Thread != m.ID {
		t.Errorf("a reply told %+v, %v, want the thread %s alone (reply %s)", told, err, m.ID, reply.ID)
	}
}

func headersOf(t *testing.T, raw string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if raw == "" || raw == "null" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("headers %s: %v", raw, err)
	}
	return out
}

// A module that tells a conversation through its own store takes the
// conversation's next position through the outbox it was handed, in its
// transaction; what it tells moves nothing a list shows.
func TestAModulesMessageOnAConversationsTopicTakesItsPosition(t *testing.T) {
	p := newPositions(t)
	ctx := context.Background()
	inner := outbox.Table(p.pool)
	head, lastMsg := p.head("seq"), p.head("last_msg_seq")
	write := p.asModule
	previewed := `{"channelId":"` + p.channel.String() + `","messageId":"` + p.old.ID.String() + `","type":"message.previewed"}`
	if err := write(previewed, chat.ChannelTopic(p.channel)); err != nil {
		t.Fatal(err)
	}
	payload, headers := p.lastEntry()
	positioned := strings.Contains(payload, `"seq": `+strconv.FormatInt(head+1, 10)+`,`)
	if p.head("seq") != head+1 || p.head("last_msg_seq") != lastMsg || !positioned || len(headersOf(t, headers)) != 0 {
		t.Errorf("head %d after %d, last message %d, payload %s, headers %s", p.head("seq"), head, p.head("last_msg_seq"), payload, headers)
	}
	got, err := p.lists.Of(p.asBob, p.channel, head, 0)
	if err != nil || len(got.Items) != 1 || got.Items[0].Kind != "message.previewed" || got.Items[0].MessageID != p.old.ID {
		t.Errorf("the changes after %d: %+v, %v, want the preview of the message", head, got, err)
	}
	// One that carries a position already, and one on another topic, pass as they are.
	for _, c := range []struct{ key, payload string }{
		{chat.ChannelTopic(p.channel), `{"seq":99,"type":"x"}`},
		{chat.UserTopic(p.ada), `{"type":"x"}`},
		{chat.PublicChannels, `{"type":"x"}`},
	} {
		if err := write(c.payload, c.key); err != nil {
			t.Fatal(err)
		}
	}
	if p.head("seq") != head+1 {
		t.Errorf("the head moved to %d for messages that take no position", p.head("seq"))
	}
	// Who is told is chat's to say: the headers went, here and on a message
	// that took no position.
	var forged int
	err = p.pool.Pool().QueryRow(ctx, `SELECT count(*) FROM outbox.outbox_entries
		WHERE headers::text LIKE '%advance%' AND message_type IN ('message.previewed')`).Scan(&forged)
	if err != nil || forged != 0 {
		t.Errorf("%d messages of another writer kept the headers that say who is told, %v", forged, err)
	}
	head = p.head("seq") - 1
	// Outside a transaction a conversation is not told: its position and
	// its message would not commit together.
	loose := rhooutbox.NewWriterWithoutTransactionCheck(postgres.Positioning(inner))
	err = loose.Write(ctx, rhooutbox.WriteParams{
		Topic: outbox.Realtime, RoutingKey: chat.ChannelTopic(p.channel), MessageID: uuid.NewV7().String(), MessageType: "x", Payload: []byte(`{"type":"x"}`),
	})
	if err == nil || p.head("seq") != head+1 {
		t.Errorf("a message outside a transaction: %v, head %d", err, p.head("seq"))
	}
}

// must2 fails the test on err and returns v.
func must2[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// asModule tells each of the topics in one transaction through the
// positioning outbox, as a module does, with headers a module has no
// business to set.
func (p *positions) asModule(payload string, keys ...string) error {
	ctx := context.Background()
	events := outbox.NewWriter(postgres.Positioning(outbox.Table(p.pool)), nil)
	tx, err := p.pool.Pool().Begin(ctx)
	if err != nil {
		p.t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	for _, key := range keys {
		e := outbox.Live(key, "message.previewed", []byte(payload))
		e.Headers = map[string]string{"advance": "9.9.9.9", "thread": p.old.ID.String()}
		err = events.Write(kitoutbox.WithTx(ctx, tx), e)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// A writer tells two conversations in one transaction in the order of
// their ids; the other way round is refused, as it could wait for a
// transaction that takes them in order, and nothing of it is kept.
func TestAWriterTellsConversationsInTheOrderOfTheirIds(t *testing.T) {
	p := newPositions(t)
	second := must2(p.rooms.CreateChannel(p.asAda, channels.NewChannel{Name: "second", Kind: chat.KindPublic}))(t)
	low, high := chat.ChannelTopic(p.channel), chat.ChannelTopic(second.ID)
	if p.channel.Compare(second.ID) > 0 {
		low, high = high, low
	}
	if err := p.asModule(`{"type":"x"}`, low, high); err != nil {
		t.Errorf("two conversations in the order of their ids: %v", err)
	}
	// One it holds already is told again, whatever came between.
	if err := p.asModule(`{"type":"x"}`, low, high, low, high); err != nil {
		t.Errorf("a conversation the transaction holds, told again: %v", err)
	}
	before := p.head("seq")
	if err := p.asModule(`{"type":"x"}`, high, low); err == nil {
		t.Error("two conversations against the order of their ids were told")
	}
	if p.head("seq") != before {
		t.Errorf("the refused transaction moved the head from %d to %d", before, p.head("seq"))
	}
}
