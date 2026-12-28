// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A mention of an outside agent while its conversation is being switched
// off waits for the revocation and then reads it: the revocation holds
// the conversation's rules exclusively until it commits, and the
// invocation takes them shared before it reads them. Without the lock the
// mention read the switch as it was, got a read handle, and committed it
// after the revocation had ended the handles there.
func TestAMentionWaitsForARevocationUnderWay(t *testing.T) {
	pool, store, port, agent := outsideAgent(t)
	ctx := context.Background()
	asker, channel := uuid.NewV7(), uuid.NewV7()
	revoking, release, revoked := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	// A failure below still ends the revocation's transaction, before the
	// database is dropped.
	releaseOnce := sync.OnceFunc(func() { close(release) })
	t.Cleanup(func() {
		releaseOnce()
		if err := <-revoked; err != nil {
			t.Errorf("the revocation: %v", err)
		}
	})
	go func() {
		revoked <- store.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
			if err := tx.LockRules(ctx, invocations.RuleLock{Channel: channel, Exclusive: true}); err != nil {
				return err
			}
			if err := tx.TurnOff(ctx, invocations.Switch{ChannelID: channel, OffBy: asker, OffAt: time.Now()}); err != nil {
				return err
			}
			close(revoking)
			<-release
			return nil
		})
	}()
	<-revoking
	type result struct {
		got chat.Invoked
		err error
	}
	asked := make(chan result, 1)
	go func() {
		var r result
		// In a transaction of its own, as chat asks it in the message's.
		r.err = store.InTx(ctx, func(ctx context.Context, _ invocations.Store) error {
			var err error
			r.got, err = port.Invoke(ctx, chat.Invoke{
				AgentID: agent, AgentKind: identity.KindService, Channel: chat.Channel{ID: channel, Kind: chat.KindPrivate},
				Message: chat.Message{ID: uuid.NewV7(), ChannelID: channel}, ReplyID: uuid.NewV7(),
				AskerID: asker, AskerMember: true, Asked: chat.AskedByMention, Members: []uuid.UUID{asker},
				AskerReads: chat.Grant{Reach: chat.ReachConversation},
			})
			return err
		})
		asked <- r
	}()
	testdb.AwaitLockWait(t, pool, 1)
	releaseOnce()
	r := <-asked
	if r.err != nil || !r.got.NotAsked {
		t.Fatalf("the mention behind the revocation: %+v, %v", r.got, r.err)
	}
}

// The steps that ask an agent wait for each other, not for the rules'
// locks: a message that holds the steps' lock may go on to wait for a
// conversation's rules, and one that holds those never waits for it.
func TestStepsWaitForEachOtherAlone(t *testing.T) {
	pool, store, _, agent := outsideAgent(t)
	ctx := context.Background()
	held, release, first, second := make(chan struct{}), make(chan struct{}), make(chan error, 1), make(chan error, 1)
	go func() {
		first <- store.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
			if err := tx.LockStepCalls(ctx, agent); err != nil {
				return err
			}
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	err := store.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
		return tx.LockRules(ctx, invocations.RuleLock{Agent: agent, Exclusive: true})
	})
	if err != nil {
		t.Errorf("the agent's rules beside a step: %v", err)
	}
	go func() {
		second <- store.InTx(ctx, func(ctx context.Context, tx invocations.Store) error { return tx.LockStepCalls(ctx, agent) })
	}()
	testdb.AwaitLockWait(t, pool, 1)
	close(release)
	if err := errors.Join(<-first, <-second); err != nil {
		t.Error(err)
	}
	if err := store.LockStepCalls(ctx, agent); err == nil {
		t.Error("the steps' lock outside a transaction holds nothing")
	}
}

// outsideAgent is the chat port on the test database with the workspace's
// switch on and one organization's outside agent, opted in, whose webhook
// sends to agent.example.
func outsideAgent(t *testing.T) (*pgxbackend.Pool, *postgres.Store, invocations.Chat, uuid.UUID) {
	t.Helper()
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	agent := uuid.NewV7()
	err := store.InTx(context.Background(), func(ctx context.Context, tx invocations.Store) error {
		if err := tx.SetWorkspace(ctx, true, time.Now()); err != nil {
			return err
		}
		return tx.PutOptIn(ctx, invocations.Envelope{AgentID: agent, Version: invocations.EnvelopeVersion, OptedInBy: uuid.NewV7(), OptedInAt: time.Now()})
	})
	if err != nil {
		t.Fatal(err)
	}
	s := invocations.NewService(invocations.Ports{
		Store: store, People: invocationstest.People{},
		Agents:   invocationstest.Agents{agent: {Account: invocations.Account{Kind: identity.KindService}, Owner: invocations.Nobody}},
		Webhooks: invocationstest.Webhooks{Hosts: map[uuid.UUID]string{agent: "agent.example"}},
	})
	return pool, store, invocations.NewChat(s, func(string) bool { return true }), agent
}
