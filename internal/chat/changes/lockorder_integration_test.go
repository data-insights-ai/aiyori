// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package changes_test

import (
	"context"
	"testing"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Two transactions that change the same two conversations, each naming
// them in the other's order, take the heads in one order: the second
// waits for the first and neither is the victim of a deadlock. It runs
// against PostgreSQL, where a head's row is locked to the commit, and on
// the kernel, whose flush orders the positions.
func TestTwoConversationsChangedInOppositeOrderDoNotDeadlock(t *testing.T) {
	pool, service, first, second := twoConversations(t)
	ctx := context.Background()
	// Each head exists, so both transactions lock rows and none inserts.
	change := func(order ...uuid.UUID) error {
		return service.Kernel().InTx(ctx, func(ctx context.Context, _ chat.Store, events *chat.Events) error {
			for _, id := range order {
				events.Add(chat.ChannelEvent(chat.ChannelUpdated, id))
			}
			return nil
		})
	}
	if err := change(first, second); err != nil {
		t.Fatal(err)
	}

	// A transaction holds the first conversation's head, so both changes
	// queue behind it: each has taken nothing yet, whichever it named first.
	holder, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := holder.Exec(ctx, `SELECT 1 FROM chat.channel_heads WHERE channel_id = $1 FOR UPDATE`, first); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	go func() { done <- change(first, second) }()
	go func() { done <- change(second, first) }()
	testdb.AwaitLockWait(t, pool, 2)
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Errorf("a change of both conversations failed: %v", err)
		}
	}
	for _, id := range []uuid.UUID{first, second} {
		var seq int64
		if err := pool.Pool().QueryRow(ctx, `SELECT seq FROM chat.channel_heads WHERE channel_id = $1`, id).Scan(&seq); err != nil || seq != 3 {
			t.Errorf("conversation %s is at %d, %v, want 3 changes", id, seq, err)
		}
	}
}

// twoConversations is chat's core on a fresh database with two channels,
// the one with the lower id first.
func twoConversations(t *testing.T) (*pgxbackend.Pool, *chat.Service, uuid.UUID, uuid.UUID) {
	t.Helper()
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	store := testdb.ChatStore(pool)
	service := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New())
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	rooms := channels.New(service, store)
	var ids [2]uuid.UUID
	for i, name := range []string{"one", "two"} {
		c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: name, Kind: chat.KindPublic})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = c.ID
	}
	if ids[0].Compare(ids[1]) > 0 {
		ids[0], ids[1] = ids[1], ids[0]
	}
	return pool, service, ids[0], ids[1]
}
