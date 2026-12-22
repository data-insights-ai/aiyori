// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package onetrip_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/onetrip"
)

// wire is a transaction that keeps what each trip to the database sent.
type wire struct {
	pgx.Tx
	trips [][]string
	fail  error
}

func (w *wire) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	var sent []string
	for _, q := range b.QueuedQueries {
		sent = append(sent, q.SQL)
	}
	w.trips = append(w.trips, sent)
	return results{fail: w.fail}
}

func (w *wire) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	w.trips = append(w.trips, []string{sql})
	return nil, nil
}

func (w *wire) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	w.trips = append(w.trips, []string{sql})
	return row{}
}

type results struct {
	pgx.BatchResults
	fail error
}

func (r results) Close() error { return r.fail }

type row struct{}

func (row) Scan(...any) error { return nil }

func write(ctx context.Context, t *testing.T, sql string) {
	t.Helper()
	tx, ok := pgxbackend.TxFromContext(ctx)
	if !ok {
		t.Fatal("no transaction")
	}
	if tag, err := tx.Exec(ctx, sql); err != nil || tag != (pgconn.CommandTag{}) {
		t.Fatalf("%s: %v, %v", sql, tag, err)
	}
}

// The writes go together, and a read sees those before it.
func TestTheWritesOfAChangeGoTogether(t *testing.T) {
	t.Parallel()
	w := &wire{}
	err := onetrip.Do(pgxbackend.WithTx(t.Context(), w), func(ctx context.Context) error {
		write(ctx, t, "a")
		write(ctx, t, "b")
		tx, _ := pgxbackend.TxFromContext(ctx)
		if err := tx.QueryRow(ctx, "read").Scan(); err != nil {
			return err
		}
		write(ctx, t, "c")
		return nil
	})
	want := [][]string{{"a", "b"}, {"read"}, {"c"}}
	if err != nil || !slices.EqualFunc(w.trips, want, slices.Equal) {
		t.Errorf("trips %v, %v, want %v", w.trips, err, want)
	}
}

// A write that fails fails the change, at the read after it or at the end;
// a change that fails by itself sends nothing.
func TestAFailedWriteFailsTheChange(t *testing.T) {
	t.Parallel()
	down := errors.New("a constraint")
	for name, then := range map[string]func(context.Context, pgx.Tx) error{
		"at the end":      func(context.Context, pgx.Tx) error { return nil },
		"at a row's read": func(ctx context.Context, tx pgx.Tx) error { return tx.QueryRow(ctx, "read").Scan() },
		"at a read": func(ctx context.Context, tx pgx.Tx) error {
			rows, err := tx.Query(ctx, "read")
			if err == nil {
				rows.Close()
				return rows.Err()
			}
			return err
		},
	} {
		w := &wire{fail: down}
		err := onetrip.Do(pgxbackend.WithTx(t.Context(), w), func(ctx context.Context) error {
			write(ctx, t, "a")
			tx, _ := pgxbackend.TxFromContext(ctx)
			return then(ctx, tx)
		})
		if !errors.Is(err, down) || len(w.trips) != 1 {
			t.Errorf("%s: %v after %v", name, err, w.trips)
		}
	}
	w := &wire{}
	err := onetrip.Do(pgxbackend.WithTx(t.Context(), w), func(ctx context.Context) error {
		write(ctx, t, "a")
		return down
	})
	if !errors.Is(err, down) || len(w.trips) != 0 {
		t.Errorf("a failed change: %v, sent %v", err, w.trips)
	}
	if err := onetrip.Do(t.Context(), func(context.Context) error { return nil }); err == nil {
		t.Error("taken outside a transaction")
	}
}
