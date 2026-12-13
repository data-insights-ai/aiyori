// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// threadSeq is a thread's position, 0 before its first news.
func (p *positions) threadSeq(root uuid.UUID) int64 {
	p.t.Helper()
	return p.number(`SELECT coalesce((SELECT seq FROM chat.thread_heads WHERE channel_id = $1 AND root_id = $2), 0)`, root)
}

// reply posts a reply of bob's in the thread of root.
func (p *positions) reply(root uuid.UUID) (chat.MessageView, error) {
	return p.posts.Post(p.asBob, p.channel, chat.NewMessage{Markdown: "an answer", ThreadRootID: root})
}

// openAnswer is a reply in the thread of root that is an open answer, as
// the api queues one, for the work login to close.
func (p *positions) openAnswer(root uuid.UUID) chat.Message {
	p.t.Helper()
	m, err := p.reply(root)
	if err == nil {
		err = p.store.SetAnswer(p.t.Context(), m.ID, chat.Answer{State: chat.AnswerWriting})
	}
	if err != nil {
		p.t.Fatal(err)
	}
	return chat.Message{ID: m.ID, ChannelID: p.channel, ThreadRootID: root}
}

// closeAsWork closes an open answer as the work login does when its run
// ends: the answer's row, then the conversation's head and the thread's.
func (p *positions) closeAsWork(work *postgres.Store, answer chat.Message) error {
	ctx := context.Background()
	return work.InTx(ctx, func(ctx context.Context, in chat.Store) error {
		tx, _ := in.(*postgres.Store)
		if _, err := tx.MessageForUpdate(ctx, answer.ID); err != nil {
			return err
		}
		closed := answer
		closed.Answer = chat.Answer{State: chat.AnswerDone, ClosedAt: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)}
		if err := tx.SetAnswer(ctx, answer.ID, closed.Answer); err != nil {
			return err
		}
		return tx.Emit(ctx, chat.AnswerClosedEvent(closed))
	})
}

func (p *positions) workStore() *postgres.Store {
	return postgres.NewStore(testdb.Pool(p.t, p.name, "aiyori_work"), outbox.NewWriter(outbox.Table(p.pool), nil))
}

// A thread's position is the position its newest reply took; sync lists a
// follower's thread once its position moved after the cursor, and the
// followed threads carry the same position (ADR 0032).
func TestAThreadsPositionIsItsNewestReplys(t *testing.T) {
	p := newPositions(t)
	root := p.post(p.asAda, "a question")
	if got := p.threadSeq(root.ID); got != 0 {
		t.Fatalf("a thread without a reply has position %d, want 0", got)
	}
	first, err := p.lists.Sync(p.asAda, "")
	if err != nil || len(first.Threads) != 0 {
		t.Fatalf("a reset: %+v, %v; want no threads", first.Threads, err)
	}
	reply, err := p.reply(root.ID)
	if err != nil {
		t.Fatal(err)
	}
	seq := p.seqOf(reply)
	if got := p.threadSeq(root.ID); got != seq {
		t.Errorf("the thread's position: %d, want its reply's %d", got, seq)
	}
	got, err := p.lists.Sync(p.asAda, first.Cursor)
	if err != nil || len(got.Threads) != 1 {
		t.Fatalf("after a reply: %+v, %v; want ada's thread", got.Threads, err)
	}
	if th := got.Threads[0]; th.RootID != root.ID || th.ChannelID != p.channel || th.Seq != seq {
		t.Errorf("the thread: %+v, want %v at %d", th, root.ID, seq)
	}
	// From the new cursor nothing new comes; a cursor another database's
	// transaction held back repeats the thread as it was (settled).
	after, _ := p.lists.Sync(p.asAda, got.Cursor)
	for _, th := range after.Threads {
		if th.RootID != root.ID || th.Seq != seq {
			t.Errorf("from the new cursor: %+v, want at most the thread again", after.Threads)
		}
	}
	if p.settled(after.Cursor) {
		if rest, _ := p.lists.Sync(p.asAda, after.Cursor); len(rest.Threads) != 0 {
			t.Errorf("from a settled cursor: %+v, want nothing", rest.Threads)
		}
	}
	// Bob follows it by his reply.
	if theirs, _ := p.lists.Sync(p.asBob, first.Cursor); len(theirs.Threads) != 1 {
		t.Errorf("bob, who replied: %+v, want the thread", theirs.Threads)
	}
	named, err := p.reads.ThreadsByRoot(p.asAda, []uuid.UUID{root.ID})
	if err != nil || len(named) != 1 || named[0].Seq != seq || named[0].Unread != 1 {
		t.Errorf("ada's thread by its first message: %+v, %v; want it at %d with one unread", named, err, seq)
	}
}

// The work login closes an assistant's answer in a thread: the thread
// takes the position the close took, and the work login writes no first
// message for it (00020 refuses that).
func TestAnAnswerClosedInAThreadByTheWorkLoginMovesTheThread(t *testing.T) {
	p := newPositions(t)
	root := p.post(p.asAda, "a question")
	answer := p.openAnswer(root.ID)
	replied := p.threadSeq(root.ID)
	if err := p.closeAsWork(p.workStore(), answer); err != nil {
		t.Fatalf("closing as the work login: %v", err)
	}
	if got, head := p.threadSeq(root.ID), p.head("seq"); got != head || got <= replied {
		t.Errorf("the thread's position %d, want the close's %d", got, head)
	}
}

// A reply locks its first message before the head, and a close holds its
// answer and then the head; the thread's position comes after the head on
// both, so neither waits on the other in turn and both commit.
func TestAReplyAndACloseInOneThreadBothCommit(t *testing.T) {
	p := newPositions(t)
	root := p.post(p.asAda, "a question")
	answer := p.openAnswer(root.ID)
	work := p.workStore()
	// Only a superuser sees what another login's session waits on.
	watcher := testdb.Pool(t, p.name, "postgres")
	head := p.hold(`SELECT 1 FROM chat.channel_heads WHERE channel_id = $1 FOR UPDATE`)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Go(func() { errs[0] = p.closeAsWork(work, answer) })
	testdb.AwaitLockWait(t, watcher, 1)
	wg.Go(func() { _, errs[1] = p.reply(root.ID) })
	testdb.AwaitLockWait(t, watcher, 2)
	if err := head.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	for i, what := range []string{"the close", "the reply"} {
		if errs[i] != nil {
			t.Errorf("%s: %v", what, errs[i])
		}
	}
	if got, last := p.threadSeq(root.ID), p.head("seq"); got != last {
		t.Errorf("the thread's position %d, want the later change's %d", got, last)
	}
}

// Retention removes a whole thread: its position goes with its first
// message, and another thread's stays.
func TestAThreadsPositionGoesWithItsFirstMessage(t *testing.T) {
	p := newPositions(t)
	gone, kept := p.post(p.asAda, "an old question"), p.post(p.asAda, "a newer one")
	for _, root := range []uuid.UUID{gone.ID, kept.ID} {
		if _, err := p.reply(root); err != nil {
			t.Fatal(err)
		}
	}
	err := p.store.InTx(t.Context(), func(ctx context.Context, in chat.Store) error {
		tx, _ := in.(*postgres.Store)
		_, err := tx.DeleteThreads(ctx, []uuid.UUID{gone.ID}, time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := p.number(`SELECT count(*) FROM chat.thread_heads WHERE channel_id = $1 AND root_id = $2`, gone.ID); n != 0 {
		t.Errorf("the removed thread keeps %d position rows", n)
	}
	if p.threadSeq(kept.ID) == 0 {
		t.Error("the other thread lost its position")
	}
}

// A row only reading made keeps no newest reply, so a reply updates its
// thread's followers alone (00038); once that reader follows, the row
// takes the thread's newest reply and lists the thread in its place.
func TestOnlyFollowedRowsTrackAThreadsNewestReply(t *testing.T) {
	p := newPositions(t)
	ctx := t.Context()
	root := p.post(p.asAda, "a question")
	first, err := p.reply(root.ID)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := p.store.MarkThreadRead(ctx, root.ID, p.carol, first.ID, time.Now())
	if err != nil || !moved {
		t.Fatalf("carol reads the thread: %v, %v", moved, err)
	}
	second, err := p.reply(root.ID)
	if err != nil {
		t.Fatal(err)
	}
	newest := func(user, reply uuid.UUID) bool {
		t.Helper()
		return p.number(`SELECT count(*) FROM chat.thread_reads
			WHERE $1::uuid IS NOT NULL AND root_id = $2 AND user_id = $3 AND last_reply_id IS NOT DISTINCT FROM $4`,
			root.ID, user, reply) == 1
	}
	if !newest(p.ada, second.ID) {
		t.Fatal("ada, who wrote the first message and follows, does not have the newest reply")
	}
	if newest(p.carol, second.ID) {
		t.Error("a reply updated the row of carol, who only read the thread")
	}
	changed, err := p.store.SetThreadFollowing(ctx, root.ID, p.carol, true)
	if err != nil || !changed {
		t.Fatalf("carol follows: %v, %v", changed, err)
	}
	if !newest(p.carol, second.ID) {
		t.Error("following did not give carol's row the thread's newest reply")
	}
}
