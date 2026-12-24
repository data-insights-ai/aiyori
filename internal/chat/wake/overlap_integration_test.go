// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package wake_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// counted counts the answers' jobs; a rolled back one counts too, so a
// second is seen even then.
type counted struct{ jobs atomic.Int32 }

func (c *counted) EnqueueTx(context.Context, pgx.Tx, chat.AnswerJob) error {
	c.jobs.Add(1)
	return nil
}

func (c *counted) EnqueueObserveTx(context.Context, pgx.Tx, chat.ObserveJob) error { return nil }
func (c *counted) EnqueueStopTx(context.Context, pgx.Tx, answers.StopJob) error    { return nil }

// Two wakes of one reply id overlap (two jobs of one workflow run at its
// assistant step): neither sees the other's reply before it inserts, the
// second waits on the primary key, and when the first commits it finds
// the answer open. One answer, one job, no error; a wake of the same id
// for another assistant is refused.
func TestTwoWakesOfOneReplyOpenOneAnswer(t *testing.T) {
	pool, _ := testdb.New(t)
	adaID, bot, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	accounts := assistants.AssistantAccounts{
		Accounts: chattest.Accounts{adaID: true, bot: true, other: true}, Assistants: map[uuid.UUID]bool{bot: true, other: true},
	}
	ada := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, Role: identity.RoleMember})
	jobs := &counted{}
	plain, stalled := testdb.ChatStore(pool, jobs), testdb.NewStalled(pool)
	stalled.Store = plain
	on := func(store chat.Store) *wake.Service {
		return wake.New(chat.NewService(store, accounts, membackend.New()), store)
	}
	chats := chat.NewService(plain, accounts, membackend.New())
	rooms := channels.New(chats, plain)
	general, err := rooms.CreateChannel(ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{bot, other} {
		if _, err := rooms.AddMember(ada, general.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	req := wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: bot, For: adaID, ChannelID: general.ID, Asked: chat.AskedByWorkflow,
		Wake: wakes.Wake{Kind: wakes.WakeWorkflow, ItemID: uuid.NewV7(), Instruction: "x", BilledChannelID: general.ID},
	}
	taken := req
	taken.AssistantID = other

	var wg sync.WaitGroup
	t.Cleanup(func() { stalled.Release(); wg.Wait() }) // also when the test stops early
	run := func(s *wake.Service, r wake.Request, want error) {
		wg.Go(func() {
			if err := s.WakeAssistant(t.Context(), r); !errors.Is(err, want) {
				t.Errorf("wake: %v, want %v", err, want)
			}
		})
	}
	run(on(stalled), req, nil)
	<-stalled.Inserted
	run(on(plain), req, nil)
	run(on(plain), taken, chat.ErrIDTaken)
	testdb.AwaitLockWait(t, pool, 2)
	stalled.Release()
	wg.Wait()
	m, err := chats.Message(ada, req.ReplyID)
	if err != nil || m.AuthorID != bot || m.Answer.State != chat.AnswerQueued || jobs.jobs.Load() != 1 {
		t.Errorf("answer %+v of %v, %v, %d jobs; want one open answer of the assistant", m.Answer, m.AuthorID, err, jobs.jobs.Load())
	}
}
