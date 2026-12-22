// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// linkWorld is the groups service with chat's group links as its
// Channels and itself as chat's Groups, both on pool, as serve wires
// them: Ada created the groups and the channels.
type linkWorld struct {
	store           *postgres.Store
	service         *groups.Service
	chats           *chat.Service
	links           *grouplinks.Service
	rooms           *channels.Service
	ada, bob, carol uuid.UUID
	asAda           context.Context
	now             time.Time
}

// newLinkWorld builds the world on pool.
func newLinkWorld(t *testing.T, pool *pgxbackend.Pool) *linkWorld {
	t.Helper()
	return newLinkWorldOn(t, pool, testdb.ChatStore(pool))
}

// newLinkWorldOn builds the world on pool with chat on chatStore; opts
// are chat's, such as its audit log.
func newLinkWorldOn(t *testing.T, pool *pgxbackend.Pool, chatStore cores.ChatStore, opts ...chat.Option) *linkWorld {
	t.Helper()
	w := &linkWorld{ada: account(t, pool), bob: account(t, pool), carol: account(t, pool), now: time.Now().UTC().Truncate(time.Microsecond)}
	w.store = postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	w.chats = chat.NewService(chatStore, chattest.Accounts{w.ada: true, w.bob: true, w.carol: true}, membackend.New(), opts...)
	w.links, w.rooms = grouplinks.New(w.chats, chatStore), channels.New(w.chats, chatStore)
	people := &groupstest.People{}
	people.Enable(w.ada, w.bob, w.carol)
	w.service = groups.NewService(groups.Ports{Store: w.store, People: people, Channels: w.links})
	w.chats.SetGroups(w.service)
	w.asAda = identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.ada, Role: identity.RoleMember})
	return w
}

// group stores a group Ada created.
func (w *linkWorld) group(ctx context.Context, t *testing.T, handle string) groups.Group {
	t.Helper()
	g := groups.Group{ID: uuid.NewV7(), Handle: handle, DisplayName: handle, CreatedBy: w.ada, CreatedAt: w.now, UpdatedAt: w.now}
	if err := w.store.InTx(ctx, func(ctx context.Context, tx groups.Store) error { return tx.Insert(ctx, g) }); err != nil {
		t.Fatal(err)
	}
	return g
}

// channel is a private channel Ada created.
func (w *linkWorld) channel(t *testing.T, name string) uuid.UUID {
	t.Helper()
	c, err := w.rooms.CreateChannel(w.asAda, channels.NewChannel{Name: name, Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

// join puts Bob into g.
func (w *linkWorld) join(ctx context.Context, g groups.Group) error {
	return w.member(ctx, g, w.bob, true)
}

// member puts person into g, or takes them out.
func (w *linkWorld) member(ctx context.Context, g groups.Group, person uuid.UUID, in bool) error {
	return w.store.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
		if _, err := tx.ForUpdate(ctx, g.ID); err != nil {
			return err
		}
		var err error
		if in {
			_, err = groups.Join(ctx, tx, g.ID, person, w.now)
		} else {
			_, err = groups.Part(ctx, tx, g.ID, person)
		}
		return err
	})
}

// Chat's links run inside the group's lock and the group's follow,
// recheck and linker's recheck run chat inside theirs: on a pool of one
// connection, whose guard refuses a second one inside a transaction,
// each joins the transaction it runs in and finishes.
func TestGroupLinksJoinTheGroupsTransactionOnAPoolOfOne(t *testing.T) {
	_, name := testdb.New(t)
	pool := testdb.Connect(t, testdb.Server()+" dbname="+name+" user=aiyori_app pool_max_conns=1")
	// A wedged pool waits for ever; the deadline turns it into a failure.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	w := newLinkWorld(t, pool)
	g, c := w.group(ctx, t, "ops"), w.channel(t, "ops")
	if _, err := w.links.Link(w.asAda, c, g.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := w.join(ctx, g); err != nil {
		t.Fatal(err)
	}
	if err := w.service.Follow(ctx, g.ID, w.bob); err != nil {
		t.Fatal(err)
	}
	members, err := w.chats.MemberIDs(ctx, c)
	if err != nil || !slices.Contains(members, w.bob) {
		t.Fatalf("members %v, %v: Bob came through the group", members, err)
	}
	if err := w.service.Recheck(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.service.RecheckLinker(ctx, w.ada, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
}

// Links and unlinks, which hold the groups and then lock their channel,
// race the groups' follows, rechecks and linker's rechecks, which lock
// the groups and then chat's channels, on two groups and two channels
// named in both orders: every transaction takes the groups before the
// channels, so none is the victim of a deadlock (40P01).
func TestLinksAndTheGroupsChangesAtOnceDoNotDeadlock(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := t.Context()
	w := newLinkWorld(t, pool)
	gs := []groups.Group{w.group(ctx, t, "ops"), w.group(ctx, t, "dev")}
	cs := []uuid.UUID{w.channel(t, "ops"), w.channel(t, "dev")}
	for _, g := range gs {
		if err := w.join(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	const rounds = 10
	errs := make(chan error, 2*3*rounds)
	var wg sync.WaitGroup
	for i := range 2 {
		g, c, other := gs[i], cs[i], cs[1-i]
		wg.Go(func() {
			for range rounds {
				errs <- w.relink(g.ID, c, other)
			}
		})
		wg.Go(func() {
			for range rounds {
				errs <- errors.Join(w.service.Follow(ctx, g.ID, w.bob), w.service.Recheck(ctx, g.ID))
			}
		})
		wg.Go(func() {
			for range rounds {
				errs <- w.service.RecheckLinker(ctx, w.ada, c)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// relink links group to both channels and unlinks it from them in the
// other order; a link or unlink another round made first is no failure.
func (w *linkWorld) relink(group, first, second uuid.UUID) error {
	var errs []error
	for _, to := range []uuid.UUID{first, second} {
		if _, err := w.links.Link(w.asAda, to, group, false); !errors.Is(err, chat.ErrConflict) {
			errs = append(errs, err)
		}
	}
	for _, from := range []uuid.UUID{second, first} {
		if err := w.links.Unlink(w.asAda, from, group); !errors.Is(err, chat.ErrNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// stallingStore is chat's store that, once armed, holds the first two
// channel locks taken until both are held. Then the one that holds last
// waits on until the other session waits on a lock, so the other goes on
// first: it records and reaches for a channel the last one holds.
type stallingStore struct {
	cores.ChatStore
	t      *testing.T
	pool   *pgxbackend.Pool
	last   uuid.UUID // the channel whose holder lets the other go first
	armed  atomic.Bool
	locked atomic.Int32
	both   chan struct{}
}

// InTx implements chat.Store, handing fn this store.
func (s *stallingStore) InTx(ctx context.Context, fn func(context.Context, chat.Store) error) error {
	return s.ChatStore.InTx(ctx, func(ctx context.Context, _ chat.Store) error { return fn(ctx, s) })
}

// ChannelForUpdate implements chat.Store.
func (s *stallingStore) ChannelForUpdate(ctx context.Context, id uuid.UUID) (chat.Channel, error) {
	c, err := s.ChatStore.ChannelForUpdate(ctx, id)
	if !s.armed.Load() || err != nil {
		return c, err
	}
	switch s.locked.Add(1) {
	case 1:
	case 2:
		close(s.both)
	default:
		return c, err
	}
	select {
	case <-s.both:
	case <-time.After(testdb.LockWaitLimit):
		s.t.Error("the other follow took no channel lock")
	}
	if id == s.last {
		testdb.AwaitLockWait(s.t, s.pool, 1)
	}
	return c, err
}

// Two follows whose groups share a channel, each recording in the audit
// log whom it added to each channel: ops is linked to both channels and
// dev to the second only. Each follow is held after it locked its first
// channel until the other holds its own; then ops records and reaches for
// the second channel, which dev holds, and only then dev records. The
// audit chain's lock is taken only right before a follow commits, after
// its channels, so dev commits, ops goes on, and neither is the victim of
// a deadlock (40P01), as it was when the record took the lock at once.
func TestTwoFollowsRecordingInTheAuditLogDoNotDeadlock(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := t.Context()
	var lost bytes.Buffer // what the audit log could not append
	logger := slog.New(slog.NewTextHandler(&lost, nil))
	trail := auditing.Config{
		ChainKeys: []kitauditlog.ChainKey{auditing.ChainKey(bytes.Repeat([]byte{3}, 32))},
		CursorKey: bytes.Repeat([]byte{4}, 32), Retention: audit.DefaultRetention,
	}
	audits, err := trail.Service(trail.Log(pool, logger, nil), logger)
	if err != nil {
		t.Fatal(err)
	}
	store := &stallingStore{ChatStore: testdb.ChatStore(pool), t: t, pool: pool, both: make(chan struct{})}
	w := newLinkWorldOn(t, pool, store, chat.WithAudit(audits))
	ops, dev := w.group(ctx, t, "ops"), w.group(ctx, t, "dev")
	first, second := w.channel(t, "first"), w.channel(t, "second")
	store.last = second
	for _, link := range []struct {
		g groups.Group
		c uuid.UUID
	}{{ops, first}, {ops, second}, {dev, second}} {
		if _, err := w.links.Link(w.asAda, link.c, link.g.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.member(ctx, ops, w.bob, true), w.member(ctx, dev, w.carol, true)); err != nil {
		t.Fatal(err)
	}

	store.armed.Store(true)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Go(func() { errs[0] = w.service.Follow(ctx, ops.ID, w.bob) })
	wg.Go(func() { errs[1] = w.service.Follow(ctx, dev.ID, w.carol) })
	wg.Wait()
	if err := errors.Join(errs...); err != nil || lost.Len() > 0 {
		t.Fatalf("the follows: %v; the audit log: %s", err, lost.String())
	}

	admin := identity.WithPrincipal(ctx, identity.Principal{UserID: w.ada, Role: identity.RoleAdmin})
	page, err := audits.List(admin, audit.Filter{Action: audit.MemberAdded}, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(page.Items))
	for _, e := range page.Items {
		got = append(got, e.Target)
	}
	want := []string{chat.MemberTarget(first, w.bob), chat.MemberTarget(second, w.bob), chat.MemberTarget(second, w.carol)}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("member.added entries %v, want %v", got, want)
	}
}

// Everyone a group brought leaves with its link in the unlink's own
// transaction, through writes that go to the database together: each
// takes a position of the conversation, leaves a line in it and a change
// on their own topic, and the outbox tells it all in order. A second
// unlink, whose people an earlier release left behind, is the sweep's.
func TestEveryoneAGroupBroughtLeavesWithItsLink(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := t.Context()
	w := newLinkWorld(t, pool)
	g, c := w.group(ctx, t, "ops"), w.channel(t, "ops")
	if err := errors.Join(w.member(ctx, g, w.bob, true), w.member(ctx, g, w.carol, true)); err != nil {
		t.Fatal(err)
	}
	for round, end := range []func() error{
		func() error { return w.links.Unlink(w.asAda, c, g.ID) },
		func() error {
			if _, err := pool.Pool().Exec(ctx, "DELETE FROM chat.channel_groups WHERE channel_id = $1", c); err != nil {
				return err
			}
			n, err := w.service.Sweep(ctx)
			if n != 2 {
				t.Errorf("the sweep took out %d, want 2", n)
			}
			return err
		},
	} {
		if _, err := w.links.Link(w.asAda, c, g.ID, false); err != nil {
			t.Fatal(err)
		}
		if members, err := w.chats.MemberIDs(ctx, c); err != nil || len(members) != 3 {
			t.Fatalf("round %d: members %v, %v with the link, want 3", round, members, err)
		}
		if err := end(); err != nil {
			t.Fatal(err)
		}
		if members, err := w.chats.MemberIDs(ctx, c); err != nil || !slices.Equal(members, []uuid.UUID{w.ada}) {
			t.Errorf("round %d: members %v, %v, want Ada alone", round, members, err)
		}
		toldOfLeaving(t, pool, c, 2*(round+1))
	}
}

// toldOfLeaving checks that left people left channel c: a change, a line,
// an event and the end of their requests each, with no gap in the
// conversation's positions.
func toldOfLeaving(t *testing.T, pool *pgxbackend.Pool, c uuid.UUID, left int) {
	t.Helper()
	count := func(query string, args ...any) int {
		var n int
		if err := pool.Pool().QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for what, n := range map[string]int{
		"changes":        count("SELECT count(*) FROM chat.channel_changes WHERE channel_id = $1 AND kind = 'member.removed'", c),
		"lines":          count("SELECT count(*) FROM chat.messages WHERE channel_id = $1 AND system->>'kind' IN ('left', 'removed')", c),
		"events":         count("SELECT count(*) FROM outbox.outbox_entries WHERE message_type = 'member.removed'"),
		"ended requests": count("SELECT count(*) FROM outbox.outbox_entries WHERE message_type = 'notify.gone'"),
	} {
		if n != left {
			t.Errorf("%d %s, want %d", n, what, left)
		}
	}
	if gaps := count("SELECT max(seq) - count(*) FROM chat.channel_changes WHERE channel_id = $1", c); gaps != 0 {
		t.Errorf("%d gaps in the conversation's positions", gaps)
	}
}
