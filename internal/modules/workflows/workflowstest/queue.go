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
	retired []Retirement
}

// EnqueueTx records runID.
func (q *Queue) EnqueueTx(_ context.Context, _ pgx.Tx, runID uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ids = append(q.ids, runID)
	return nil
}

// RequeueTx records runID like EnqueueTx.
func (q *Queue) RequeueTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error {
	return q.EnqueueTx(ctx, tx, runID)
}

// Enqueued returns the runs enqueued since it was last asked.
func (q *Queue) Enqueued() []uuid.UUID {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.ids
	q.ids = nil
	return out
}

// RetireTx records the retirement.
func (q *Queue) RetireTx(_ context.Context, _ pgx.Tx, accountID, workflowID uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.retired = append(q.retired, Retirement{AccountID: accountID, WorkflowID: workflowID})
	return nil
}

// Retired returns the accounts whose retirement was enqueued since it
// was last asked.
func (q *Queue) Retired() []Retirement {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.retired
	q.retired = nil
	return out
}

// Retirement is an enqueued retirement: the account, and the workflow
// that keeps it when it has it.
type Retirement struct {
	AccountID, WorkflowID uuid.UUID
}

// Accounts are the accounts of rs.
func Accounts(rs []Retirement) []uuid.UUID {
	out := make([]uuid.UUID, len(rs))
	for i, r := range rs {
		out[i] = r.AccountID
	}
	return out
}
