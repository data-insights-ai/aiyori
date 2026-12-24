// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// sent keeps the last statement a pool sent.
type sent struct{ last pgx.TraceQueryStartData }

// TraceQueryStart implements pgx.QueryTracer.
func (s *sent) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.last = d
	return ctx
}

// TraceQueryEnd implements pgx.QueryTracer.
func (*sent) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Everyone's list of what waits reads the suggestions that do, by their
// index, and not the edits in effect, of which each document keeps many.
func TestTheListOfSuggestionsReadsNoEditInEffect(t *testing.T) {
	pool, name := testdb.New(t)
	channel, at := uuid.NewV7(), time.Now()
	for _, sql := range []string{
		`INSERT INTO documents.documents (id, channel_id, message_id, title, version, tree_schema, tree, created_at, updated_at)
		 SELECT uuidv7(), $1, uuidv7(), 'Plan', 1, 1, '{}', $2, $2 FROM generate_series(1, 300)`,
		`INSERT INTO documents.edits (id, document_id, suggested, version, changes, range_froms, range_tos, created_at)
		 SELECT uuidv7(), d.id, d.channel_id = $1 AND n = 1, 1, '[]', '{}', '{}', $2::timestamptz - n * interval '1 minute'
		 FROM documents.documents d CROSS JOIN generate_series(1, 100) n`,
	} {
		if _, err := pool.Pool().Exec(t.Context(), sql, channel, at); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := pgx.Connect(t.Context(), testdb.Server()+" dbname="+name+" user=aiyori_migrate")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close(context.Background()) }()
	if _, err := owner.Exec(t.Context(), "ANALYZE documents.documents, documents.edits"); err != nil {
		t.Fatal(err)
	}

	traced := &sent{}
	in := testdb.Traced(t, name, traced)
	got, err := postgres.NewStore(in, outbox.NewWriter(outbox.Table(in), nil)).Suggestions(t.Context(), []uuid.UUID{channel}, time.Time{}, uuid.UUID{}, 50)
	if err != nil || len(got) != 50 {
		t.Fatalf("suggestions: %d %v", len(got), err)
	}
	rows, err := pool.Pool().Query(t.Context(), "EXPLAIN "+traced.last.SQL, traced.last.Args...)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if plan := strings.Join(lines, "\n"); !strings.Contains(plan, "edits_waiting") || strings.Contains(plan, "Seq Scan on edits") {
		t.Errorf("the plan:\n%s", plan)
	}
}
