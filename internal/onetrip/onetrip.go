// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package onetrip sends the many writes of one change to PostgreSQL
// together: a change for a thousand people waits for the database once and
// not a thousand times, while it holds its locks. The writes stay the
// stores' own (a sqlc query, rho-kit's outbox insert), each a statement;
// only their waiting goes.
package onetrip

import (
	"context"
	"errors"
	"fmt"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Do runs fn on the transaction ctx carries, with its writes (Exec) held
// back and sent together: at the latest when fn returned, before that when
// fn reads. A write in fn hears neither its rows nor its failure; Do
// returns the first failure, after which the transaction is lost, as after
// any other. fn must begin no savepoint.
func Do(ctx context.Context, fn func(context.Context) error) error {
	tx, ok := pgxbackend.TxFromContext(ctx)
	if !ok {
		return errors.New("onetrip: outside a transaction")
	}
	held := &heldBack{Tx: tx, writes: &pgx.Batch{}}
	if err := fn(pgxbackend.WithTx(ctx, held)); err != nil {
		return err
	}
	return held.send(ctx)
}

// heldBack is a transaction whose writes wait for the next read or send.
type heldBack struct {
	pgx.Tx
	writes *pgx.Batch
}

// Exec implements pgx.Tx: the statement waits.
func (h *heldBack) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	h.writes.Queue(sql, args...)
	return pgconn.CommandTag{}, nil
}

// Query implements pgx.Tx, after the writes that wait.
func (h *heldBack) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if err := h.send(ctx); err != nil {
		return nil, err
	}
	return h.Tx.Query(ctx, sql, args...)
}

// QueryRow implements pgx.Tx, after the writes that wait.
func (h *heldBack) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if err := h.send(ctx); err != nil {
		return failedRow{err}
	}
	return h.Tx.QueryRow(ctx, sql, args...)
}

func (h *heldBack) send(ctx context.Context) error {
	if h.writes.Len() == 0 {
		return nil
	}
	writes := h.writes
	h.writes = &pgx.Batch{}
	if err := h.SendBatch(ctx, writes).Close(); err != nil {
		return fmt.Errorf("send %d writes: %w", writes.Len(), err)
	}
	return nil
}

// failedRow is the row of a read that was not asked.
type failedRow struct{ err error }

// Scan implements pgx.Row.
func (r failedRow) Scan(...any) error { return r.err }
