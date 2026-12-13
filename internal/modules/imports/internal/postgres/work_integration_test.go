// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// goneChats says every message is gone, as chat would of deleted ones.
type goneChats struct{ imports.Chats }

func (goneChats) Gone(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) { return ids, nil }

// The daily walk runs in the work role as aiyori_work: it reads and
// forgets what imports gave messages that are gone.
func TestTheWorkRoleForgetsWhatImportsGaveGoneMessages(t *testing.T) {
	pool, name := testdb.New(t)
	ctx := t.Context()
	app := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil), &queue{})
	m := uuid.NewV7()
	if err := app.PutGiven(ctx, []imports.Given{{MessageID: m, UserID: uuid.NewV7(), What: "ack", RunID: uuid.NewV7()}}); err != nil {
		t.Fatal(err)
	}
	work := testdb.Pool(t, name, "aiyori_work")
	store := postgres.NewStore(work, outbox.NewWriter(outbox.Table(work), nil), &queue{})
	service := imports.NewService(imports.Ports{Store: store, Chats: goneChats{}}, imports.DefaultSettings)
	if n, err := service.ForgetGone(ctx); err != nil || n != 1 {
		t.Fatalf("the walk as aiyori_work: %d, %v", n, err)
	}
	if had, err := app.GivenTo(ctx, m); err != nil || len(had) != 0 {
		t.Errorf("left %v, %v", had, err)
	}
}
