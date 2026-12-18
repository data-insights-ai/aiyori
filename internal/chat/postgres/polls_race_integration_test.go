// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// stall is chat's store whose first caller of a poll's lock (atPoll) or
// of replacing a vote (else) stops there, its transaction open, until
// release: a second caller then has to wait on the database's lock.
type stall struct {
	*postgres.Store
	atPoll bool
	// atSeal stops at sealing an anonymous poll instead, its rows locked.
	atSeal  bool
	first   atomic.Bool
	reached chan struct{}
	release func()
	freed   chan struct{}
}

// stalled is the round and the forms of w on a stall, at the poll's lock
// or at a replaced vote.
func (w *pollWorld) stalled(t *testing.T, atPoll bool) (*stall, *polls.Service, *forms.Service) {
	t.Helper()
	return w.stalledAt(t, &stall{Store: w.store, atPoll: atPoll})
}

// stalledAt is stalled on s.
func (w *pollWorld) stalledAt(t *testing.T, s *stall) (*stall, *polls.Service, *forms.Service) {
	t.Helper()
	s.reached, s.freed = make(chan struct{}), make(chan struct{})
	s.release = sync.OnceFunc(func() { close(s.freed) })
	t.Cleanup(s.release)
	core := chat.NewService(s, chattest.Accounts{w.ada: true, w.bob: true, w.cyd: true}, membackend.New(),
		chat.WithClock(func() time.Time { return *w.now }))
	core.SetHolds(w.holds)
	return s, polls.New(core, s), forms.New(core, s)
}

// InTx implements chat.Store; the transaction rides on ctx.
func (s *stall) InTx(ctx context.Context, fn func(context.Context, chat.Store) error) error {
	return s.Store.InTx(ctx, func(ctx context.Context, _ chat.Store) error { return fn(ctx, s) })
}

func (s *stall) hold(ctx context.Context) {
	if !s.first.CompareAndSwap(false, true) {
		return
	}
	close(s.reached)
	select {
	case <-s.freed:
	case <-ctx.Done():
	}
}

// PollForUpdate implements polls.Closing.
func (s *stall) PollForUpdate(ctx context.Context, messageID uuid.UUID) (chat.Poll, error) {
	p, err := s.Store.PollForUpdate(ctx, messageID)
	if s.atPoll && err == nil {
		s.hold(ctx)
	}
	return p, err
}

// ErasePersonal implements chat.Store; atSeal stops after it too.
func (s *stall) ErasePersonal(ctx context.Context, userID uuid.UUID, h chat.Held) error {
	err := s.Store.ErasePersonal(ctx, userID, h)
	if s.atSeal && err == nil {
		s.hold(ctx)
	}
	return err
}

// SealPoll implements polls.BallotBox.
func (s *stall) SealPoll(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error) {
	voters, err := s.Store.SealPoll(ctx, messageID)
	if s.atSeal && err == nil {
		s.hold(ctx)
	}
	return voters, err
}

// ReplaceInteractionAnswer implements forms.Store.
func (s *stall) ReplaceInteractionAnswer(ctx context.Context, a chat.InteractionAnswer, keep bool) error {
	err := s.Store.ReplaceInteractionAnswer(ctx, a, keep)
	if !s.atPoll && !s.atSeal && err == nil {
		s.hold(ctx)
	}
	return err
}

// both runs first, and second once first holds its locks, waits until
// second waits on one of them, then lets first go and returns their errors.
func both(t *testing.T, w *pollWorld, s *stall, first, second func() error) []error {
	t.Helper()
	done := make(chan error, 2)
	go func() { done <- first() }()
	<-s.reached
	go func() { done <- second() }()
	testdb.AwaitLockWait(t, w.pool, 1)
	s.release()
	return []error{<-done, <-done}
}

// outboxCount counts the outbox's messages of the type whose payload names id.
func (w *pollWorld) outboxCount(t *testing.T, messageType, id string) int {
	t.Helper()
	var n int
	err := w.pool.Pool().QueryRow(t.Context(),
		`SELECT count(*) FROM outbox.outbox_entries WHERE message_type = $1 AND payload::text LIKE '%' || $2 || '%'`, messageType, id).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Two apis' rounds at once remind once and close once: the second settles
// a poll only after the first committed, and finds nothing left to do.
func TestTwoRoundsAtOnceRemindAndCloseOnce(t *testing.T) {
	w := newPollWorld(t)
	remind, closes := w.now.Add(time.Hour), w.now.Add(2*time.Hour)
	m := must(w.posts.Post(w.as(w.ada), w.channel, chat.NewMessage{Markdown: "Offsite?", Poll: &chat.NewPoll{
		Options: []string{"Yes", "No"}, RemindAt: &remind, ClosesAt: &closes,
	}}))(t)
	for _, at := range []time.Time{remind, closes} {
		*w.now = at
		s, round, _ := w.stalled(t, true)
		pass := func() error { _, err := round.Round(context.Background()); return err }
		for _, err := range both(t, w, s, pass, pass) {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if n := w.outboxCount(t, notify.RequestType, polls.ReminderID(m.ID).String()); n != 1 {
		t.Errorf("%d reminders, want one", n)
	}
	if n := w.outboxCount(t, string(chat.PollClosed), m.ID.String()); n != 1 {
		t.Errorf("%d poll.closed, want one", n)
	}
}

// One person's two changes of their vote at once, under a hold, keep each
// replaced vote: the second replaces the first's, not the one both read.
func TestTwoChangesOfAVoteAtOnceKeepEachReplacedVote(t *testing.T) {
	w := newPollWorld(t)
	m := must(w.posts.Post(w.as(w.ada), w.channel, chat.NewMessage{Markdown: "Lunch?", Poll: &chat.NewPoll{
		Options: []string{"Pizza", "Sushi", "Salad"},
	}}))(t)
	w.vote(t, m, false, "1")
	s, _, buttons := w.stalled(t, false)
	change := func(value string) func() error {
		return func() error {
			_, err := buttons.Answer(w.as(w.bob), m.ID, chat.Answering{
				Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{value}}}, Replace: true,
			})
			return err
		}
	}
	*w.now = w.now.Add(time.Minute)
	for _, err := range both(t, w, s, change("2"), change("3")) {
		if err != nil {
			t.Fatal(err)
		}
	}
	answers := heldAnswers(t, w.kept, w.hold, m)
	replaced := 0
	for _, a := range answers {
		if !a.ReplacedAt.IsZero() {
			replaced++
		}
	}
	if len(answers) != 3 || replaced != 2 {
		t.Errorf("the hold keeps %+v, want the first vote, the vote that replaced it, and the last", answers)
	}
}
