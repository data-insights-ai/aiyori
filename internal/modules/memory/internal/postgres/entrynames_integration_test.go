// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// query is the named query of queries/entries.sql with its sqlc.arg
// parameters numbered in order of first use, as sqlc numbers them.
func query(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("queries/entries.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(b), "-- name: "+name+" ")
	if !found {
		t.Fatalf("no query %s", name)
	}
	rest, _, _ = strings.Cut(rest, "\n-- name: ")
	var lines []string
	for _, l := range strings.Split(rest, "\n")[1:] {
		if !strings.HasPrefix(strings.TrimSpace(l), "--") {
			lines = append(lines, l)
		}
	}
	params := map[string]int{}
	return regexp.MustCompile(`sqlc\.arg\((\w+)\)`).ReplaceAllStringFunc(strings.Join(lines, "\n"), func(m string) string {
		p := m[len("sqlc.arg(") : len(m)-1]
		if _, ok := params[p]; !ok {
			params[p] = len(params) + 1
		}
		return fmt.Sprintf("$%d", params[p])
	})
}

// The queries that find a person's names on the entries, which an erasure
// and the hourly sweep run under chat's holds lock, can read each name
// column by its index rather than the whole table.
func TestTheNameQueriesUseTheirIndexes(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := t.Context()
	tx, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // only read
	if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	ids := []uuid.UUID{uuid.NewV7()}
	for name, indexes := range map[string][]string{
		"ForgetOwner":     {"entries_owner"},
		"ForgetProposer":  {"entries_proposed_by"},
		"ForgetRequester": {"entries_requested_by"},
		"ForgetConfirmer": {"entries_confirmed_by"},
		"NamingMessages":  {"entries_owner", "entries_proposed_by", "entries_requested_by", "entries_confirmed_by"},
	} {
		args := []any{ids}
		if name != "NamingMessages" {
			args = []any{ids, ids, ids}
		}
		rows, err := tx.Query(ctx, "EXPLAIN "+query(t, name), args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var plan strings.Builder
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			plan.WriteString(line + "\n")
		}
		rows.Close()
		for _, index := range indexes {
			if !strings.Contains(plan.String(), index) {
				t.Errorf("%s does not read %s:\n%s", name, index, plan.String())
			}
		}
		if strings.Contains(plan.String(), "Seq Scan") {
			t.Errorf("%s scans the table:\n%s", name, plan.String())
		}
	}
}

// The sweep meets a held action item, its reminder gone already, every
// hour: it leaves the row as it is instead of writing it again.
func TestTheSweepLeavesAHeldUnchangedEntryUnwritten(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	ctx := t.Context()
	ada := uuid.NewV7()
	e := oldEntry()
	e.Kind, e.OwnerID = memory.KindActionItem, ada
	if err := s.InsertEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	version := func() string {
		t.Helper()
		var xmin string
		if err := pool.Pool().QueryRow(ctx, "SELECT xmin::text FROM memory.entries WHERE id = $1", e.ID).Scan(&xmin); err != nil {
			t.Fatal(err)
		}
		return xmin
	}
	before := version()
	held := memory.HeldCheck{Checked: []uuid.UUID{e.MessageID}, Keep: []uuid.UUID{e.MessageID}}

	err := s.InTx(ctx, func(ctx context.Context, tx memory.Store) error { return tx.ForgetErased(ctx, []uuid.UUID{ada}, held) })
	if err != nil {
		t.Fatal(err)
	}
	if after := version(); after != before {
		t.Errorf("the held entry was written again: xmin %s, then %s", before, after)
	}
	got, err := s.Entry(ctx, e.ID)
	if err != nil || got.OwnerID != ada {
		t.Errorf("the held entry's owner %v, %v", got.OwnerID, err)
	}
}
