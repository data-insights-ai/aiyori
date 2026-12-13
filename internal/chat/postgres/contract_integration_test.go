// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/contract"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the contracts the fake holds, as the app login: every
// query, constraint and grant they need, and as the work role where only
// it may. Its jobs go to a queue that takes them in the store's
// transaction, as the assistant module's does.
func TestTheStoreHoldsTheStoreContracts(t *testing.T) {
	contract.Run(t, func(t *testing.T) contract.Stores {
		pool, name := testdb.New(t)
		return contract.Stores{API: storeOn(pool), Work: storeOn(testdb.Pool(t, name, "aiyori_work"))}
	})
}

// storeOn is the store on pool, with a queue for its jobs.
func storeOn(pool *pgxbackend.Pool) *postgres.Store {
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	store.SetAnswerQueue(txQueue{})
	return store
}

// txQueue takes a job only in a transaction.
type txQueue struct{}

func (txQueue) EnqueueTx(_ context.Context, tx pgx.Tx, _ chat.AnswerJob) error { return inTx(tx) }
func (txQueue) EnqueueObserveTx(_ context.Context, tx pgx.Tx, _ chat.ObserveJob) error {
	return inTx(tx)
}
func (txQueue) EnqueueStopTx(_ context.Context, tx pgx.Tx, _ answers.StopJob) error { return inTx(tx) }

func inTx(tx pgx.Tx) error {
	if tx == nil {
		return errors.New("no transaction")
	}
	return nil
}
