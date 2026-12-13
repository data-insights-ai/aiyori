// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A linked group against the schema, as the app login: its members join
// through it, one added by hand stays when they leave the group, two
// groups keep a member until the last goes, and unlinking takes those who
// came only through it.
func TestGroupLinksAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ownerID, adaID, bobID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	store := testdb.ChatStore(pool)
	chats := chat.NewService(store, chattest.Accounts{ownerID: true, adaID: true, bobID: true}, membackend.New())
	ops, dev := uuid.NewV7(), uuid.NewV7()
	chats.SetGroups(&chattest.GroupsBy{Groups: chattest.Groups{ops: {adaID, bobID}, dev: {adaID}}, Creators: map[uuid.UUID]uuid.UUID{ops: ownerID, dev: ownerID}})
	rooms, links := channels.New(chats, store), grouplinks.New(chats, store)
	owner := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ownerID, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(owner, channels.NewChannel{Name: "ops", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.AddMember(owner, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	for _, g := range []uuid.UUID{ops, dev} {
		if _, err := links.Link(owner, c.ID, g, false); err != nil {
			t.Fatal(err)
		}
	}
	through, err := links.Through(owner, c.ID)
	if err != nil || len(through[adaID]) != 2 || len(through[bobID]) != 0 {
		t.Fatalf("through %v, %v: Bob came by hand", through, err)
	}
	if err := links.Follow(t.Context(), ops, bobID, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := links.Unlink(owner, c.ID, ops); err != nil {
		t.Fatal(err)
	}
	if got := memberIDs(t, chats, owner, c.ID); !slices.Contains(got, bobID) || !slices.Contains(got, adaID) {
		t.Fatalf("members %v: Bob by hand, Ada through dev", got)
	}
	if err := links.Follow(t.Context(), dev, adaID, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := memberIDs(t, chats, owner, c.ID); slices.Contains(got, adaID) {
		t.Errorf("members %v: Ada's last group let her go", got)
	}
	if ls, err := links.Links(owner, c.ID); err != nil || len(ls) != 1 || ls[0].GroupID != dev {
		t.Errorf("links %+v, %v", ls, err)
	}
}

func memberIDs(t *testing.T, chats *chat.Service, ctx context.Context, channelID uuid.UUID) []uuid.UUID {
	t.Helper()
	ms, err := chats.Members(ctx, channelID)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]uuid.UUID, len(ms))
	for i, m := range ms {
		out[i] = m.UserID
	}
	return out
}

// An add by hand forgets the groups a member came through, and a removal
// by hand holds against an older membership, in the schema.
func TestTheWayInByHandAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ownerID, adaID := uuid.NewV7(), uuid.NewV7()
	store := testdb.ChatStore(pool)
	chats := chat.NewService(store, chattest.Accounts{ownerID: true, adaID: true}, membackend.New())
	ops := uuid.NewV7()
	chats.SetGroups(&chattest.GroupsBy{Groups: chattest.Groups{ops: {adaID}}, Creators: map[uuid.UUID]uuid.UUID{ops: ownerID}})
	rooms, links := channels.New(chats, store), grouplinks.New(chats, store)
	owner := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ownerID, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(owner, channels.NewChannel{Name: "ops", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := links.Link(owner, c.ID, ops, false); err != nil {
		t.Fatal(err)
	}
	joined := time.Now().Add(-time.Hour)
	if _, err := rooms.AddMember(owner, c.ID, adaID); err != nil {
		t.Fatal(err)
	}
	if through, err := links.Through(owner, c.ID); err != nil || len(through[adaID]) != 0 {
		t.Fatalf("through %v, %v: Ada is in by hand", through, err)
	}
	if err := rooms.RemoveMember(owner, c.ID, adaID); err != nil {
		t.Fatal(err)
	}
	if err := links.Follow(t.Context(), ops, adaID, true, joined); err != nil {
		t.Fatal(err)
	}
	if got := memberIDs(t, chats, owner, c.ID); slices.Contains(got, adaID) {
		t.Errorf("members %v: an older membership brought Ada back", got)
	}
	if err := links.Follow(t.Context(), ops, adaID, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := memberIDs(t, chats, owner, c.ID); !slices.Contains(got, adaID) {
		t.Errorf("members %v: joining again brings Ada in", got)
	}
}

// A leave through one group while a join through another is in flight:
// both lock the channel first, so the leave reads the join's row once it
// committed and the member stays. The race is forced: the join holds the
// channel with its row uncommitted while the leave queues behind it.
func TestALeaveWaitsForAJoinThroughAnotherGroup(t *testing.T) {
	pool, _ := testdb.New(t)
	ownerID, adaID := uuid.NewV7(), uuid.NewV7()
	store := testdb.ChatStore(pool)
	chats := chat.NewService(store, chattest.Accounts{ownerID: true, adaID: true}, membackend.New())
	ops, dev := uuid.NewV7(), uuid.NewV7()
	chats.SetGroups(chattest.Groups{ops: {adaID}, dev: {adaID}})
	rooms, links := channels.New(chats, store), grouplinks.New(chats, store)
	owner := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ownerID, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(owner, channels.NewChannel{Name: "ops", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := links.Link(owner, c.ID, ops, false); err != nil {
		t.Fatal(err)
	}
	join, err := pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = join.Rollback(t.Context()) }()
	if _, err := join.Exec(t.Context(), `SELECT 1 FROM chat.channels WHERE id = $1 FOR UPDATE`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := join.Exec(t.Context(), `INSERT INTO chat.member_groups (channel_id, user_id, group_id) VALUES ($1, $2, $3)`, c.ID, adaID, dev); err != nil {
		t.Fatal(err)
	}
	left := make(chan error, 1)
	go func() { left <- links.Follow(t.Context(), ops, adaID, false, time.Time{}) }()
	testdb.AwaitLockWait(t, pool, 1)
	if err := join.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-left; err != nil {
		t.Fatal(err)
	}
	through, err := links.Through(owner, c.ID)
	if err != nil || !slices.Equal(through[adaID], []uuid.UUID{dev}) {
		t.Fatalf("through %v, %v", through, err)
	}
	if got := memberIDs(t, chats, owner, c.ID); !slices.Contains(got, adaID) {
		t.Errorf("members %v: Ada still comes through dev", got)
	}
}
