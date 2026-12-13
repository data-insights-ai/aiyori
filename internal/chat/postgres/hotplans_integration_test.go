// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// What every open conversation runs all the time (posting, reading,
// syncing, listing, reacting) reads an index under the generic plan,
// which pgx's prepared statements get after five runs: no table that
// grows with the workspace is read whole. The plan is PostgreSQL's
// EXPLAIN (GENERIC_PLAN) of each statement the operations sent.
func TestHotQueriesUseAnIndexUnderTheGenericPlan(t *testing.T) {
	pool, name := testdb.New(t)
	traced := &statements{}
	ada, bob := uuid.NewV7(), uuid.NewV7()
	accounts := chattest.Accounts{ada: true, bob: true}
	setup := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	rooms := channels.New(chat.NewService(setup, accounts, membackend.New()), setup)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	var general uuid.UUID
	for _, room := range []string{"general", "random", "deals", "help"} {
		c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: room, Kind: chat.KindPublic})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rooms.Join(asBob, c.ID); err != nil {
			t.Fatal(err)
		}
		general = cmpOr(general, c.ID)
	}
	busyWorkspace(t, pool, name)

	// What a person does in an open conversation, twice, so a sync goes
	// on from a cursor, by a store on a pool traced records. Setting up the
	// conversations is not hot.
	in := testdb.Traced(t, name, traced)
	store := postgres.NewStore(in, outbox.NewWriter(outbox.Table(in), nil))
	core := chat.NewService(store, accounts, membackend.New())
	rooms, posts, reads := channels.New(core, store), messages.New(core, store), reading.New(core, store)
	root := must(posts.Post(asBob, general, chat.NewMessage{Markdown: "a question"}))(t)
	reply := must(posts.Post(asAda, general, chat.NewMessage{Markdown: "an answer", ThreadRootID: root.ID}))(t)
	synced := must(changes.New(core, store).Sync(asAda, ""))(t)
	for range 2 {
		m := must(posts.Post(asBob, general, chat.NewMessage{Markdown: "news"}))(t)
		check(t, reads.MarkRead(asAda, general, m.ID))
		check(t, reads.MarkUnread(asAda, m.ID))
		check(t, reads.MarkThreadRead(asAda, root.ID, reply.ID))
		check(t, reactions.New(core, store).React(asAda, m.ID, "👍"))
		synced = must(changes.New(core, store).Sync(asAda, synced.Cursor))(t)
		must(rooms.MyChannels(asAda, uuid.UUID{}, 50, nil))(t)
		must(history.New(core, store).Messages(asAda, general, uuid.UUID{}, 50))(t)
	}

	wholeReads(t, pool, traced)
}

// wholeReads fails for each statement traced whose generic plan reads a
// table that grows with the workspace whole.
func wholeReads(t *testing.T, pool *pgxbackend.Pool, traced *statements) {
	t.Helper()
	whole := regexp.MustCompile(`Seq Scan on (messages|message_versions|members|reactions|mentions|channel_changes|thread_heads|thread_reads|user_changes)\b`)
	for _, sql := range traced.named() {
		if plan := genericPlan(t, pool, sql); whole.MatchString(plan) {
			t.Errorf("%s reads a table whole under the generic plan:\n%s", nameOf(sql), plan)
		}
	}
}

// busyWorkspace gives the channels there are 500 more members and 5,000
// messages each, with their versions, changes, reactions, mentions and
// threads, and lets PostgreSQL count them, so the plans are those of a
// workspace in use rather than of an empty one.
func busyWorkspace(t *testing.T, pool *pgxbackend.Pool, name string) {
	t.Helper()
	ctx := t.Context()
	for _, sql := range []string{
		`INSERT INTO chat.messages (id, channel_id, author_id, created_at, seq)
		 SELECT uuidv7(), c.id, gen_random_uuid(), now() - n * interval '1 minute', 100000 + n
		 FROM generate_series(1, 5000) n CROSS JOIN chat.channels c`,
		`INSERT INTO chat.members (channel_id, user_id, role, joined_at)
		 SELECT c.id, p.id, 'member', now() FROM chat.channels c CROSS JOIN (SELECT gen_random_uuid() id FROM generate_series(1, 500)) p`,
		`INSERT INTO chat.message_versions (message_id, version, markdown, created_at) SELECT id, 1, 'text', created_at FROM chat.messages`,
		`INSERT INTO chat.channel_changes (channel_id, seq, kind, message_id) SELECT channel_id, seq, 'message.posted', id FROM chat.messages WHERE seq > 100000`,
		`INSERT INTO chat.reactions (message_id, emoji, user_id, created_at) SELECT id, '👍', gen_random_uuid(), created_at FROM chat.messages`,
		`INSERT INTO chat.mentions (message_id, user_id, channel_id) SELECT id, gen_random_uuid(), channel_id FROM chat.messages WHERE seq % 20 = 0`,
		`INSERT INTO chat.thread_heads (root_id, channel_id, seq) SELECT id, channel_id, 1 FROM chat.messages WHERE seq % 50 = 0`,
		`INSERT INTO chat.thread_reads (root_id, user_id) SELECT id, gen_random_uuid() FROM chat.messages WHERE seq % 50 = 0`,
		`INSERT INTO chat.user_changes (user_id, kind) SELECT gen_random_uuid(), 'saved' FROM generate_series(1, 20000)`,
	} {
		if _, err := pool.Pool().Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	analyze(t, name, "")
}

// analyze lets PostgreSQL count the tables, every one when tables is
// empty, as their owner.
func analyze(t *testing.T, name, tables string) {
	t.Helper()
	owner, err := pgx.Connect(t.Context(), testdb.Server()+" dbname="+name+" user=aiyori_migrate")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close(context.Background()) }()
	if _, err := owner.Exec(t.Context(), "ANALYZE "+tables); err != nil {
		t.Fatal(err)
	}
}

// named are the distinct statements sqlc named that the pool sent.
func (s *statements) named() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, d := range s.seen {
		if strings.HasPrefix(strings.TrimSpace(d.SQL), "-- name: ") && !slices.Contains(out, d.SQL) {
			out = append(out, d.SQL)
		}
	}
	return out
}

func nameOf(sql string) string {
	first, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(sql), "-- name: "), " ")
	return first
}

func cmpOr(a, b uuid.UUID) uuid.UUID {
	if a != (uuid.UUID{}) {
		return a
	}
	return b
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A sync looks for the followed threads that changed since its cursor by
// the transaction that changed them (thread_heads_xid). Without that
// index the planner, given a recent cursor, reads thread_heads whole, so
// every sync cost more the more threads the workspace had. The plan is
// the one of the statement with its arguments, as the first runs of a
// connection get it.
func TestSyncFindsChangedThreadsWithoutReadingThemAll(t *testing.T) {
	pool, name := testdb.New(t)
	traced := &statements{}
	ada := uuid.NewV7()
	in := testdb.Traced(t, name, traced)
	store := postgres.NewStore(in, outbox.NewWriter(outbox.Table(in), nil))
	for _, sql := range []string{
		`INSERT INTO chat.channels (id, kind, name, created_by, created_at) VALUES (uuidv7(), 'public', 'general', $1, now())`,
		`INSERT INTO chat.messages (id, channel_id, author_id, created_at, seq)
		 SELECT uuidv7(), (SELECT id FROM chat.channels), $1, now(), n FROM generate_series(1, 40000) n`,
		`INSERT INTO chat.thread_heads (root_id, channel_id, seq) SELECT id, channel_id, seq FROM chat.messages`,
		`INSERT INTO chat.thread_reads (root_id, user_id) SELECT root_id, $1 FROM chat.thread_heads WHERE seq % 300 = 0`,
		`INSERT INTO chat.thread_reads (root_id, user_id)
		 SELECT root_id, gen_random_uuid() FROM chat.thread_heads CROSS JOIN generate_series(1, 2) WHERE seq % 3 = 0`,
		`INSERT INTO chat.members (channel_id, user_id, role, joined_at)
		 SELECT id, $1, 'member', now() FROM chat.channels UNION ALL
		 SELECT id, gen_random_uuid(), 'member', now() FROM chat.channels CROSS JOIN generate_series(1, 1000)`,
	} {
		var args []any
		if strings.Contains(sql, "$1") {
			args = []any{ada}
		}
		if _, err := pool.Pool().Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	analyze(t, name, "")
	ctx := t.Context()
	var now uint64
	if err := pool.Pool().QueryRow(ctx, "SELECT pg_current_xact_id()::text::bigint").Scan(&now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ThreadsSince(ctx, ada, now, nil); err != nil {
		t.Fatal(err)
	}
	query, ok := traced.last("ThreadsSince")
	if !ok {
		t.Fatal("no ThreadsSince")
	}
	if plan := explain(t, pool, query); strings.Contains(plan, "Seq Scan on thread_heads") {
		t.Errorf("ThreadsSince reads thread_heads whole:\n%s", plan)
	}
}

// Listing the threads a person follows reads a page of their rows along
// thread_reads_followed, newest reply first, and stops: it costs the
// same however many threads they followed before. Before, it read every
// followed thread and its first message to sort them (1,600 blocks at
// 150). Both plans: the one with the arguments, as the first runs of a
// connection get it, and the generic one, which the later runs get.
func TestListingFollowedThreadsReadsAPage(t *testing.T) {
	pool, name := testdb.New(t)
	traced := &statements{}
	ada := uuid.NewV7()
	in := testdb.Traced(t, name, traced)
	store := postgres.NewStore(in, outbox.NewWriter(outbox.Table(in), nil))
	for _, sql := range []string{
		`INSERT INTO chat.channels (id, kind, name, created_by, created_at) VALUES (uuidv7(), 'public', 'general', $1, now())`,
		`INSERT INTO chat.messages (id, channel_id, author_id, created_at, seq)
		 SELECT uuidv7(), (SELECT id FROM chat.channels), $1, now(), n FROM generate_series(1, 5000) n`,
		`INSERT INTO chat.thread_reads (root_id, user_id) SELECT id, $1 FROM chat.messages`,
		`INSERT INTO chat.thread_reads (root_id, user_id) SELECT id, gen_random_uuid() FROM chat.messages CROSS JOIN generate_series(1, 2)`,
		`INSERT INTO chat.messages (id, channel_id, author_id, created_at, thread_root_id)
		 SELECT uuidv7(), channel_id, gen_random_uuid(), now(), id FROM chat.messages ORDER BY seq`,
	} {
		var args []any
		if strings.Contains(sql, "$1") {
			args = []any{ada}
		}
		if _, err := pool.Pool().Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	analyze(t, name, "")
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	core := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New())
	page := must(reading.New(core, store).MyThreads(ctx, uuid.UUID{}, 50, false))(t)
	if len(page.Items) != 50 {
		t.Fatalf("a page of %d threads", len(page.Items))
	}
	query, ok := traced.last("ThreadsOfUser")
	if !ok {
		t.Fatal("no ThreadsOfUser")
	}
	read := regexp.MustCompile(`Index Scan using thread_reads_followed on thread_reads t .*actual time=\S+ rows=(\d+)`)
	plan := explain(t, pool, pgx.TraceQueryStartData{SQL: "(ANALYZE) " + query.SQL, Args: query.Args})
	if m := read.FindStringSubmatch(plan); m == nil || must(strconv.Atoi(m[1]))(t) > 2*51 {
		t.Errorf("ThreadsOfUser reads more than a page of followed threads:\n%s", plan)
	}
	if generic := genericPlan(t, pool, query.SQL); !strings.Contains(generic, "Index Scan using thread_reads_followed on thread_reads t") {
		t.Errorf("ThreadsOfUser's generic plan sorts every followed thread:\n%s", generic)
	}
}

// genericPlan is PostgreSQL's generic plan of sql, which a connection
// runs from the sixth time on.
func genericPlan(t *testing.T, pool *pgxbackend.Pool, sql string) string {
	t.Helper()
	conn, err := pool.Pool().Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	// The simple protocol: the statement goes with its $n unbound.
	results, err := conn.Conn().PgConn().Exec(t.Context(), "EXPLAIN (GENERIC_PLAN) "+sql).ReadAll()
	if err != nil {
		t.Fatalf("%s: %v", nameOf(sql), err)
	}
	var lines []string
	for _, row := range results[0].Rows {
		lines = append(lines, string(row[0]))
	}
	return strings.Join(lines, "\n")
}
