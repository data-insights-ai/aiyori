// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against the real schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	documentstest.StoreContract(t, func(t *testing.T) documents.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	})
}

// A comment locks its document before the message, as a deletion does: the
// deletion waits for it, and a comment that comes second finds none.
func TestACommentAndADeletionTakeTurns(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	ctx, at := context.Background(), time.Now()
	d := documents.Document{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(), Title: "Plan", CreatedAt: at, UpdatedAt: at}
	err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
		return tx.Insert(ctx, d, documents.State{Schema: 1, Tree: []byte(`{"type":"doc"}`)}, 5)
	})
	if err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	err = s.InTx(ctx, func(txCtx context.Context, tx documents.Store) error {
		if err := tx.Lock(txCtx, d.ID); err != nil {
			return err
		}
		go func() {
			deleted <- s.InTx(ctx, func(ctx context.Context, tx documents.Store) error { return tx.Delete(ctx, d.ID) })
		}()
		testdb.AwaitLockWait(t, pool, 1)
		return tx.InsertComment(txCtx, documents.Comment{MessageID: uuid.NewV7(), DocumentID: d.ID})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	err = s.InTx(ctx, func(ctx context.Context, tx documents.Store) error { return tx.Lock(ctx, d.ID) })
	if !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("a comment after the deletion: %v", err)
	}
}

// Who decides on an edit locks its document before the edit, as a commit
// that moves the document's edits does: neither waits for the other with
// what the other needs.
func TestADecisionAndACommitTakeTurns(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	ctx, at := context.Background(), time.Now()
	d := documents.Document{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(), Title: "Plan", CreatedAt: at, UpdatedAt: at}
	e := documents.Edit{ID: uuid.NewV7(), DocumentID: d.ID, Suggested: true, At: at, Text: []byte(`[{}]`), Places: []documents.Range{{From: 0, To: 2}}}
	err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
		if err := tx.Insert(ctx, d, documents.State{Schema: 1, Tree: []byte(`{"type":"doc"}`)}, 5); err != nil {
			return err
		}
		return tx.InsertEdit(ctx, e)
	})
	if err != nil {
		t.Fatal(err)
	}
	decided := make(chan error, 1)
	err = s.InTx(ctx, func(txCtx context.Context, tx documents.Store) error {
		if err := tx.Lock(txCtx, d.ID); err != nil {
			return err
		}
		go func() {
			decided <- s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
				if err := tx.Lock(ctx, d.ID); err != nil {
					return err
				}
				return tx.RejectEdit(ctx, e.ID, false)
			})
		}()
		testdb.AwaitLockWait(t, pool, 1)
		return tx.MoveEdits(txCtx, 1, []documents.Edit{e})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-decided; err != nil {
		t.Errorf("the decision: %v", err)
	}
}
