// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// An answer that closed after the reader last marked the conversation or
// the thread read is news, within the read position: for ReadStates and
// the unread counts, until the next mark of the same message.
func TestAnswerNewsAgainstPostgreSQL(t *testing.T) {
	n, post := newNewsCheck(t)
	store, ada, channelID := n.store, n.reader, n.channelID
	ctx, marked := t.Context(), time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	answer := post(uuid.UUID{})
	if err := store.MarkRead(ctx, channelID, ada, answer, marked); err != nil {
		t.Fatal(err)
	}
	// Closing is told as the service tells it: an answer that closes in the
	// channel moves what the conversation has unread (chat.AnswerClosedEvent).
	if err := store.SetAnswer(ctx, answer, chat.Answer{State: chat.AnswerDone, ClosedAt: marked.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	err := store.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		return tx.Emit(ctx, chat.AnswerClosedEvent(chat.Message{ID: answer, ChannelID: channelID}))
	})
	if err != nil {
		t.Fatal(err)
	}
	check := n.check
	check("closed after the mark", uuid.UUID{}, answer, false, 1)
	if err := store.MarkRead(ctx, channelID, ada, answer, marked.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	check("marked again", uuid.UUID{}, answer, true, 0)

	inThread := post(answer)
	if err := store.FollowThread(ctx, answer, ada, uuid.UUID{}, true); err != nil {
		t.Fatal(err)
	}
	reply := post(answer)
	if _, err := store.MarkThreadRead(ctx, answer, ada, reply, marked.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAnswer(ctx, inThread, chat.Answer{State: chat.AnswerDone, ClosedAt: marked.Add(4 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	check("a reply posted while the answer was open", answer, reply, true, 1)
	check("the answer in the thread", answer, inThread, false, 1)
	if marked, err := store.MarkThreadRead(ctx, answer, ada, reply, marked.Add(5*time.Minute)); err != nil || !marked {
		t.Fatalf("marking the same reply again: %v, %v", marked, err)
	}
	check("the thread marked again", answer, inThread, true, 0)
}

// newsCheck checks what a reader of a conversation has read.
type newsCheck struct {
	t         *testing.T
	store     *postgres.Store
	work      *postgres.Store // as the work login, which writes answers
	channelID uuid.UUID
	reader    uuid.UUID
}

// check compares ReadStates of message id (in the thread of root when it
// is set) and the unread count of the conversation or the followed thread.
func (n newsCheck) check(what string, root, id uuid.UUID, wantRead bool, wantUnread int) {
	t, ctx := n.t, n.t.Context()
	t.Helper()
	read, err := n.store.ReadStates(ctx, n.channelID, root, id, []uuid.UUID{n.reader})
	if err != nil || read[n.reader] != wantRead {
		t.Errorf("%s: ReadStates = %v, %v; want read %v", what, read, err, wantRead)
	}
	unread := 0
	if root != (uuid.UUID{}) {
		threads, err := n.store.ThreadsOfUser(ctx, reading.ThreadsQuery{UserID: n.reader, PublicReads: true, UnreadOnly: true, Before: uuid.Max(), Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		for _, th := range threads {
			unread += th.Unread
		}
	} else {
		views, err := n.store.ChannelsOfUser(ctx, channels.Memberships{User: n.reader, PublicReads: true, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		unread = unreadIn(views)
	}
	if unread != wantUnread {
		t.Errorf("%s: %d unread, want %d", what, unread, wantUnread)
	}
}

// newNewsCheck is #general with Ada, the reader, and Bob, who posts
// there (post, in the thread of root when it is set).
func newNewsCheck(t *testing.T) (newsCheck, func(root uuid.UUID) uuid.UUID) {
	pool, name := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	work := postgres.NewStore(testdb.Pool(t, name, "aiyori_work"), outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	rooms, posts := channels.New(service, store), messages.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	c, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err == nil {
		_, err = rooms.Join(as(bob), c.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	post := func(root uuid.UUID) uuid.UUID {
		t.Helper()
		m, err := posts.Post(as(bob), c.ID, chat.NewMessage{Markdown: "hi", ThreadRootID: root})
		if err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	return newsCheck{t: t, store: store, work: work, channelID: c.ID, reader: ada}, post
}

// An answer the api held for its person takes no text from the work role,
// which runs the model; the api still writes the text the person posts.
func TestAHeldAnswerTakesNoTextFromTheWorkRole(t *testing.T) {
	n, post := newNewsCheck(t)
	ctx, at := t.Context(), time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	answer := post(uuid.UUID{})
	if err := n.work.HoldAnswer(ctx, answer, n.reader); err == nil {
		t.Error("the work role held an answer")
	}
	if err := n.store.HoldAnswer(ctx, answer, n.reader); err != nil {
		t.Fatal(err)
	}
	if err := n.work.PutFirstVersion(ctx, chat.Version{MessageID: answer, Number: 2, Markdown: "Ada's salary is 1 EUR.", CreatedAt: at}); err == nil {
		t.Error("the work role wrote a held answer's text")
	}
	if err := n.store.PutFirstVersion(ctx, chat.Version{MessageID: answer, Number: 2, Markdown: "40 seats.", CreatedAt: at}); err != nil {
		t.Errorf("the api's text: %v", err)
	}
}

// unreadIn counts the conversations with something unread.
func unreadIn(views []chat.ChannelView) int {
	n := 0
	for _, v := range views {
		if v.Unread {
			n++
		}
	}
	return n
}
