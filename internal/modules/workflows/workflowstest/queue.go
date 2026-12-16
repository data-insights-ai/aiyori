// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"sync"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// Queue records the jobs a postgres store enqueues, runs' and retired
// accounts', for the store's integration tests.
type Queue struct {
	mu      sync.Mutex
	ids     []uuid.UUID
	retired []uuid.UUID
}

// EnqueueTx records runID.
func (q *Queue) EnqueueTx(_ context.Context, _ pgx.Tx, runID uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ids = append(q.ids, runID)
	return nil
}

// Enqueued returns the runs enqueued since it was last asked.
func (q *Queue) Enqueued() []uuid.UUID {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.ids
	q.ids = nil
	return out
}

// RetireTx records accountID.
func (q *Queue) RetireTx(_ context.Context, _ pgx.Tx, accountID uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.retired = append(q.retired, accountID)
	return nil
}

// Retired returns the accounts whose retirement was enqueued since it
// was last asked.
func (q *Queue) Retired() []uuid.UUID {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.retired
	q.retired = nil
	return out
}
