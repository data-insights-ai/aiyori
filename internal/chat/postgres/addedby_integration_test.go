// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Taking back an add waits for a removal and re-add of the same member
// running at the same moment, and then finds the membership someone
// else's: it stays. Without the channel lock before the check, the check
// reads the old row and the delete takes the new one.
func TestTakingBackAnAddWaitsForARemovalAndReAdd(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob, eve := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	store := testdb.ChatStore(pool)
	rooms := channels.New(chat.NewService(store, chattest.Accounts{ada: true, bob: true, eve: true}, membackend.New()), store)
	asAda := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(t.Context(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "team", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.AddMember(asAda, c.ID, bob); err != nil {
		t.Fatal(err)
	}
	m, added, err := rooms.AddNewMember(asBob, c.ID, eve)
	if err != nil || !added {
		t.Fatalf("bob adds eve: %v %v", added, err)
	}
	readd, err := pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = readd.Rollback(t.Context()) }()
	for _, q := range []string{
		`SELECT 1 FROM chat.channels WHERE id = $1 FOR UPDATE`,
		`DELETE FROM chat.members WHERE channel_id = $1 AND user_id = $2`,
		`INSERT INTO chat.members (channel_id, user_id, role, joined_at, added_by, read_seq) VALUES ($1, $2, 'member', now() + interval '1 minute', $3, 0)`,
	} {
		args := []any{c.ID, eve, ada}[:strings.Count(q, "$")]
		if _, err := readd.Exec(t.Context(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	taken := make(chan error, 1)
	go func() { taken <- rooms.TakeBackAdd(asBob, c.ID, eve, m.JoinedAt) }()
	testdb.AwaitLockWait(t, pool, 1)
	if err := readd.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-taken; !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("took back ada's add: %v", err)
	}
	if got, err := store.Member(t.Context(), c.ID, eve); err != nil || got.AddedBy != ada {
		t.Errorf("eve: %+v %v", got, err)
	}
}

// A membership names who added it, so only that add is taken back
// (TakeBackAdd); one who joined names nobody.
func TestAMembershipNamesWhoAddedIt(t *testing.T) {
	e := newEmbeddings(t)
	c, err := e.service.CreateChannel(e.asAda, channels.NewChannel{Name: "adds", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	adder, added, joined := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, m := range []chat.Member{
		{ChannelID: c.ID, UserID: added, Role: chat.RoleMember, AddedBy: adder},
		{ChannelID: c.ID, UserID: joined, Role: chat.RoleMember},
	} {
		if err := e.app.InsertMember(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.app.Member(t.Context(), c.ID, added)
	if err != nil || got.AddedBy != adder {
		t.Errorf("added: %+v %v", got, err)
	}
	got, err = e.app.Member(t.Context(), c.ID, joined)
	if err != nil || got.AddedBy != (uuid.UUID{}) {
		t.Errorf("joined: %+v %v", got, err)
	}
}

// A membership made from now on is a new one until something is read; one
// from before the column, which holds NULL, never is.
func TestAMembershipFromBeforeIsNoNewOne(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := testdb.ChatStore(pool)
	rooms := channels.New(chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New()), store)
	asAda := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "team", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	const before = `INSERT INTO chat.members (channel_id, user_id, role, joined_at, read_seq, first_look) VALUES ($1, $2, 'member', now(), 0, NULL)`
	if _, err := pool.Pool().Exec(t.Context(), before, c.ID, bob); err != nil {
		t.Fatal(err)
	}
	for who, want := range map[uuid.UUID]bool{ada: false, bob: true} {
		m, err := store.Member(t.Context(), c.ID, who)
		if err != nil || m.Looked != want {
			t.Errorf("looked %v %v, want %v", m.Looked, err, want)
		}
	}
}
