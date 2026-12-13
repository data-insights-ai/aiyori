// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/importstest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// queue counts the steps queued; River's insert would go with its
// transaction, which the contract queues in only when it commits.
type queue struct{ runs []uuid.UUID }

func (q *queue) EnqueueTx(_ context.Context, _ pgx.Tx, runID uuid.UUID) error {
	q.runs = append(q.runs, runID)
	return nil
}

func newStore(t *testing.T) (*postgres.Store, *queue, func() int) {
	t.Helper()
	pool, _ := testdb.New(t)
	q, woken := &queue{}, 0
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() { woken++ }), q)
	return s, q, func() int {
		var n int
		if err := pool.Pool().QueryRow(t.Context(), `SELECT count(*) FROM outbox.outbox_entries WHERE message_type = $1`, imports.EventUpdated).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if woken != n {
			t.Errorf("woken %d times for %d events", woken, n)
		}
		return n
	}
}

// The store holds the fake's contract against its schema, as the app
// login; what it told is read from the outbox.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	importstest.StoreContract(t, func(t *testing.T) (imports.Store, importstest.Told) {
		s, q, updated := newStore(t)
		return s, func() (int, int) { return updated(), len(q.runs) }
	})
}

// The People step's store holds the fake's contract on the same schema.
func TestThePeopleStoreHoldsThePeopleContract(t *testing.T) {
	importstest.PeopleContract(t, func(t *testing.T) (imports.Store, people.Store) {
		s, _, _ := newStore(t)
		return s, s.People()
	})
}
