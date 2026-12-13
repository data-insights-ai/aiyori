// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/compliancetest"
	"github.com/data-insights-ai/aiyori/internal/compliance/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against its schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	compliancetest.StoreContract(t, func(t *testing.T) compliance.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	})
}

// An event commits into the outbox with the change.
func TestAnEventCommitsWithTheChange(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	err := s.InTx(t.Context(), func(ctx context.Context, tx compliance.Store) error {
		return tx.Emit(ctx, compliance.Event{Type: compliance.RetentionUpdated, Topic: chat.PublicChannels})
	})
	if err != nil {
		t.Fatal(err)
	}
	var events int
	const count = "SELECT count(*) FROM outbox.outbox_entries WHERE message_type = $1"
	err = pool.Pool().QueryRow(t.Context(), count, string(compliance.RetentionUpdated)).Scan(&events)
	if err != nil || events != 1 {
		t.Errorf("outbox entries %d, %v", events, err)
	}
}
