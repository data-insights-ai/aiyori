// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The configuration folds accents for the app login, which writes the
// index through the trigger.
func TestTheSearchConfigurationFoldsAccentsForTheApp(t *testing.T) {
	pool, _ := testdb.New(t)
	var folded string
	err := pool.Pool().QueryRow(t.Context(), `SELECT to_tsvector('chat.search'::regconfig, 'Überprüfung')::text`).Scan(&folded)
	if err != nil || folded != "'uberprufung':1" {
		t.Errorf("to_tsvector as the app: %q, %v", folded, err)
	}
}

// statements records the SQL and arguments a pool sends.
type statements struct {
	mu   sync.Mutex
	seen []pgx.TraceQueryStartData
}

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, data)
	return ctx
}

func (*statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (s *statements) last(name string) (pgx.TraceQueryStartData, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range slices.Backward(s.seen) {
		if strings.Contains(d.SQL, "-- name: "+name+" ") {
			return d, true
		}
	}
	return pgx.TraceQueryStartData{}, false
}

// Searches by filters alone read an index for from:, in: and a date, not
// every message, and every search runs under the search timeout.
func TestFilterSearchesUseAnIndex(t *testing.T) {
	pool, name := testdb.New(t)
	traced := &statements{}
	ada := uuid.NewV7()
	in := testdb.Traced(t, name, traced)
	store := postgres.NewStore(in, outbox.NewWriter(outbox.Table(in), nil), postgres.WithSearchTimeout(250*time.Millisecond))
	service := search.New(chat.NewService(store, chattest.Accounts{ada: true}, membackend.New()), store, search.WithNames(chattest.Names{ada: "Ada"}))
	manyMessages(t, pool, name, ada)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})

	for q, index := range map[string]string{
		"from:@ada":          "messages_author",
		"in:#rare":           "messages_channel",
		"on:2026-10-01":      "messages_created",
		"from:me is:thread":  "messages_author",
		"in:#rare has:file":  "messages_channel",
		"after:2026-11-20 x": "", // words: the text index
	} {
		if _, err := service.Search(ctx, q, search.Newest, "", 0); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if index == "" {
			continue
		}
		query, ok := traced.last("SearchFiltered")
		if !ok {
			t.Fatalf("%s: no SearchFiltered", q)
		}
		if plan := explain(t, pool, query); !strings.Contains(plan, index) {
			t.Errorf("%s: the plan does not use %s:\n%s", q, index, plan)
		}
	}
	timeout, ok := traced.last("SetSearchTimeout")
	if !ok || len(timeout.Args) != 1 || timeout.Args[0] != "250ms" {
		t.Errorf("search timeout: %+v", timeout.Args)
	}
}

// manyMessages writes 4000 messages over 200 days in 20 channels, a few
// in #rare, and a few of them by ada, then lets PostgreSQL count them, so plans are those of a
// real workspace rather than of an empty one.
func manyMessages(t *testing.T, pool *pgxbackend.Pool, name string, ada uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	for _, sql := range []string{
		`INSERT INTO chat.channels (id, kind, name, created_by, created_at)
		 SELECT uuidv7(), 'public', CASE WHEN n = 0 THEN 'rare' ELSE 'c' || n END, $1, now()
		 FROM generate_series(0, 19) n`,
		`INSERT INTO chat.messages (id, channel_id, author_id, created_at)
		 SELECT uuidv7(), (SELECT id FROM chat.channels
		                   ORDER BY name = 'rare', name OFFSET CASE WHEN n % 200 = 0 THEN 19 ELSE n % 19 END LIMIT 1),
		        CASE WHEN n % 50 = 0 THEN $1 ELSE gen_random_uuid() END,
		        timestamptz '2026-11-27' - n * interval '72 minutes'
		 FROM generate_series(0, 3999) n`,
	} {
		if _, err := pool.Pool().Exec(ctx, sql, ada); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := pgx.Connect(ctx, testdb.Server()+" dbname="+name+" user=aiyori_migrate")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close(context.Background()) }()
	if _, err := owner.Exec(ctx, "ANALYZE chat.messages, chat.channels"); err != nil {
		t.Fatal(err)
	}
}

func explain(t *testing.T, pool *pgxbackend.Pool, query pgx.TraceQueryStartData) string {
	t.Helper()
	rows, err := pool.Pool().Query(t.Context(), "EXPLAIN "+query.SQL, query.Args...)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}
