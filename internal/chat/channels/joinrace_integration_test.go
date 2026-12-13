// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package channels_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A join that read the channel as public before a change to private
// committed waits in its transaction for the change and then lets nobody
// in: on PostgreSQL, where the change holds the channel's row to its
// commit.
func TestAJoinWaitsForAChannelMadePrivate(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := testdb.ChatStore(pool)
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	rooms := channels.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	c, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "team", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}

	// The change holds the row as UpdateChannel's caller does
	// (ChannelForUpdate) and commits only once the join waits on it.
	ctx := context.Background()
	change, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer change.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := change.Exec(ctx, `SELECT 1 FROM chat.channels WHERE id = $1 FOR UPDATE`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := change.Exec(ctx, `UPDATE chat.channels SET kind = 'private' WHERE id = $1`, c.ID); err != nil {
		t.Fatal(err)
	}
	joined := make(chan error, 1)
	go func() {
		_, err := rooms.Join(as(bob), c.ID)
		joined <- err
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := change.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-joined; !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("joined a channel made private meanwhile: %v", err)
	}
	if _, err := store.Member(ctx, c.ID, bob); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("bob's membership: %v", err)
	}
}
