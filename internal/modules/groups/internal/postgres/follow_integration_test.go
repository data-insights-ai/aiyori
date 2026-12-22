// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// heldChannels is chat's side of a follow: while the service holds the
// group it starts a removal of the same person, waits until that removal
// queues on the group's lock, and records what it was told.
type heldChannels struct {
	t       *testing.T
	pool    *pgxbackend.Pool
	remove  func() error
	removed chan error
	member  bool
	since   time.Time
}

func (h *heldChannels) Follow(_ context.Context, _, _ uuid.UUID, member bool, since time.Time) error {
	go func() { h.removed <- h.remove() }()
	testdb.AwaitLockWait(h.t, h.pool, 1)
	h.member, h.since = member, since
	return nil
}

func (h *heldChannels) Forget(context.Context, uuid.UUID) error { return nil }

func (h *heldChannels) Recheck(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (h *heldChannels) RecheckLinker(context.Context, uuid.UUID, uuid.UUID, []uuid.UUID) error {
	return nil
}

func (h *heldChannels) Sweep(context.Context) (int, error) { return 0, nil }

func (h *heldChannels) LinkedToPrivate(context.Context, uuid.UUID) (bool, error) { return false, nil }

// Following a member holds the group shared (Service.Follow, Service.LockGroups):
// a removal of the same person waits until chat was told, so the
// removal's own event, heard after, reads the membership it left (ADR
// 0022). The race is forced: the removal queues on the share lock while
// chat is being told; were the lock not taken, AwaitLockWait would fail.
func TestAFollowHoldsTheGroupAgainstAChange(t *testing.T) {
	pool, s, g, ada, now := opsWithAda(t, true)
	ctx := t.Context()
	if n := memberEvents(t, pool, groups.EventMemberAdded); n != 1 {
		t.Fatalf("%d added events", n)
	}
	part := func() error {
		return s.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
			if _, err := tx.ForUpdate(ctx, g.ID); err != nil {
				return err
			}
			_, err := groups.Part(ctx, tx, g.ID, ada)
			return err
		})
	}
	people := &groupstest.People{}
	people.Enable(ada)
	chat := &heldChannels{t: t, pool: pool, remove: part, removed: make(chan error, 1)}
	service := groups.NewService(groups.Ports{Store: s, People: people, Channels: chat})
	if err := service.Follow(ctx, g.ID, ada); err != nil {
		t.Fatal(err)
	}
	if err := <-chat.removed; err != nil {
		t.Fatal(err)
	}
	if !chat.member || !chat.since.Equal(now) {
		t.Errorf("told member %v since %v while locked", chat.member, chat.since)
	}
	if _, member, err := s.MemberSince(ctx, g.ID, ada); err != nil || member {
		t.Errorf("after the removal: member %v, %v", member, err)
	}
	if n := memberEvents(t, pool, groups.EventMemberRemoved); n != 1 {
		t.Errorf("%d removed events", n)
	}
}

// A link's hold (Service.LockGroups): a join meanwhile waits until the
// members were read, so its event, heard after, finds the link.
func TestAHoldKeepsAJoinWaiting(t *testing.T) {
	pool, s, g, ada, now := opsWithAda(t, false)
	ctx := t.Context()
	people := &groupstest.People{}
	people.Enable(ada)
	service := groups.NewService(groups.Ports{Store: s, People: people})
	join := func() error {
		return s.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
			if _, err := tx.ForUpdate(ctx, g.ID); err != nil {
				return err
			}
			_, err := groups.Join(ctx, tx, g.ID, ada, now)
			return err
		})
	}
	joined := make(chan error, 1)
	var read []uuid.UUID
	err := service.LockGroups(ctx, []uuid.UUID{g.ID}, func(ctx context.Context, locked map[uuid.UUID]chat.LockedGroup) error {
		go func() { joined <- join() }()
		testdb.AwaitLockWait(t, pool, 1)
		read = locked[g.ID].People
		return nil
	})
	if err != nil || len(read) != 0 {
		t.Fatalf("locked members %v, %v", read, err)
	}
	if err := <-joined; err != nil {
		t.Fatal(err)
	}
}

// rechecked is chat's side of a recheck: it records whether the link
// being made was stored when it was told, and the manager it was told.
type rechecked struct {
	heldChannels
	stored  *atomic.Bool // read across the lock, which the race detector cannot see
	after   bool
	manager uuid.UUID
}

func (r *rechecked) Recheck(_ context.Context, _, manager uuid.UUID) error {
	r.after, r.manager = r.stored.Load(), manager
	return nil
}

// A link made under a manager's right while a claim takes the group over
// (Service.LockGroups, Service.Recheck): the claim's change waits for the
// link's hold, and so does a recheck, which takes the group for update:
// it reads the link once it is stored. The recheck the claim's event
// starts reads the manager as the claim left it. The race is forced: the
// change and the recheck queue on the hold; were either lock not taken,
// AwaitLockWait would fail.
func TestARecheckWaitsForALinkInTheMaking(t *testing.T) {
	pool, s, g, ada, now := opsWithAda(t, false)
	ctx := t.Context()
	provider := signOnProvider(t, pool)
	people := &groupstest.People{}
	people.Enable(ada)
	var stored atomic.Bool
	seen := &rechecked{stored: &stored}
	service := groups.NewService(groups.Ports{Store: s, People: people, Channels: seen})
	claimed, waited := make(chan error, 1), make(chan error, 1)
	err := service.LockGroups(ctx, []uuid.UUID{g.ID}, func(ctx context.Context, locked map[uuid.UUID]chat.LockedGroup) error {
		if locked[g.ID].Manager != ada {
			t.Errorf("locked %+v: Ada manages it", locked[g.ID])
		}
		// Two other sessions, not the hold's transaction in ctx.
		go func() {
			claimed <- s.InTx(t.Context(), func(ctx context.Context, tx groups.Store) error {
				if _, err := tx.ForUpdate(ctx, g.ID); err != nil {
					return err
				}
				return tx.SetClaim(ctx, g.ID, &provider, "ops-team", now)
			})
		}()
		testdb.AwaitLockWait(t, pool, 1)
		go func() { waited <- service.Recheck(t.Context(), g.ID) }()
		testdb.AwaitLockWait(t, pool, 2)
		stored.Store(true) // the link, in chat's transaction
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(<-claimed, <-waited); err != nil {
		t.Fatal(err)
	}
	if !seen.after {
		t.Error("rechecked before the link was stored")
	}
	if err := service.Recheck(ctx, g.ID); err != nil || seen.manager != (uuid.UUID{}) {
		t.Errorf("the claim's recheck: manager %v, %v", seen.manager, err)
	}
}

// opsWithAda stores the group @ops created by Ada, with her in it when
// in.
func opsWithAda(t *testing.T, in bool) (*pgxbackend.Pool, *postgres.Store, groups.Group, uuid.UUID, time.Time) {
	t.Helper()
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	ctx, now := t.Context(), time.Now().UTC().Truncate(time.Microsecond)
	ada := account(t, pool)
	g := groups.Group{ID: uuid.NewV7(), Handle: "ops", DisplayName: "Ops", CreatedBy: ada, CreatedAt: now, UpdatedAt: now}
	err := s.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
		if err := tx.Insert(ctx, g); err != nil || !in {
			return err
		}
		_, err := groups.Join(ctx, tx, g.ID, ada, now)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return pool, s, g, ada, now
}

func memberEvents(t *testing.T, pool *pgxbackend.Pool, kind string) int {
	t.Helper()
	var n int
	if err := pool.Pool().QueryRow(t.Context(), `SELECT count(*) FROM outbox.outbox_entries WHERE message_type = $1`, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
