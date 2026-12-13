// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A write holds its channel (chat.StillMember) so that a removal, which
// locks it FOR UPDATE, waits until the write commits; a removal that
// committed first is seen. The work role, whose assistants react, may
// hold it too.
func TestAWriteHoldsItsChannelAgainstARemoval(t *testing.T) {
	pool, name := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	chats := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	part := channels.New(chats, store)
	c, err := part.CreateChannel(as(ada), channels.NewChannel{Name: "room", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.AddMember(as(ada), c.ID, bob); err != nil {
		t.Fatal(err)
	}
	a := chat.Access{Caller: identity.Principal{UserID: bob, Role: identity.RoleMember}, Channel: c.Channel}

	work := testdb.Pool(t, name, "aiyori_work")
	workStore := postgres.NewStore(work, outbox.NewWriter(outbox.Table(work), nil))
	for _, s := range []*postgres.Store{store, workStore} {
		err := s.InTx(t.Context(), func(ctx context.Context, tx chat.Store) error {
			if err := chat.StillMember(ctx, tx, a); err != nil {
				return err
			}
			// A removal now cannot take the channel until the write ends.
			removal, err := pool.Pool().Begin(t.Context())
			if err != nil {
				return err
			}
			defer func() { _ = removal.Rollback(t.Context()) }()
			if _, err := removal.Exec(t.Context(), "SET LOCAL lock_timeout = '100ms'"); err != nil {
				return err
			}
			_, err = removal.Exec(t.Context(), "SELECT 1 FROM chat.channels WHERE id = $1 FOR UPDATE", c.ID)
			if pgErr := (*pgconn.PgError)(nil); !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
				t.Errorf("a removal took the channel during the write: %v", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if err := part.RemoveMember(as(ada), c.ID, bob); err != nil {
		t.Fatal(err)
	}
	err = store.InTx(t.Context(), func(ctx context.Context, tx chat.Store) error { return chat.StillMember(ctx, tx, a) })
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a write after the removal: %v", err)
	}
}

// Two pins in one channel at once both succeed: a pin locks its channel
// FOR UPDATE and checks the member on that lock (chat.StillMemberIn), so
// it never holds a KEY SHARE that the other pin's FOR UPDATE would wait
// on while it waits on the other's (a deadlock, 40P01).
func TestTwoPinsAtOnceDoNotDeadlock(t *testing.T) {
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	chats := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New())
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	c, err := channels.New(chats, store).CreateChannel(ctx, channels.NewChannel{Name: "room", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	posting := messages.New(chats, store)
	var ids [2]uuid.UUID
	for i := range ids {
		m, err := posting.Post(ctx, c.ID, chat.NewMessage{Markdown: "pin me"})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = m.ID
	}
	// Hold the channel, so both pins wait for it and then race for it
	// together.
	hold, err := pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(t.Context(), "SELECT 1 FROM chat.channels WHERE id = $1 FOR UPDATE", c.ID); err != nil {
		t.Fatal(err)
	}
	pins := organizing.New(chats, store)
	var wg sync.WaitGroup
	var errs [2]error
	for i, id := range ids {
		wg.Go(func() { errs[i] = pins.Pin(ctx, id) })
	}
	testdb.AwaitLockWait(t, pool, 2)
	if err := hold.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		t.Fatalf("two pins at once: %v", err)
	}
	if listed, err := pins.Pins(ctx, c.ID); err != nil || len(listed) != 2 {
		t.Errorf("pins %d, %v", len(listed), err)
	}
}
