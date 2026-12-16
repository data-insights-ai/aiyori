// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against the real schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	workflowstest.StoreContract(t, func(t *testing.T) workflows.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, &audittest.Recorder{})
	})
}

// The store holds the fake's contract of the runs, enqueueing in the
// transaction that leaves a run running.
func TestTheStoreHoldsTheRunStoreContract(t *testing.T) {
	workflowstest.RunStoreContract(t, func(t *testing.T) (workflows.Store, func() []uuid.UUID) {
		pool, _ := testdb.New(t)
		q := &workflowstest.Queue{}
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), q, &audittest.Recorder{}), q.Enqueued
	})
}
