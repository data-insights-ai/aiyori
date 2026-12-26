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
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against the real schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	templatestest.StoreContract(t, func(t *testing.T) applying.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	})
}

// Applying wakes the relay once the row committed.
func TestApplyingWakesTheRelay(t *testing.T) {
	pool, _ := testdb.New(t)
	woken := 0
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() { woken++ }))
	a := applying.Applied{
		ID: uuid.NewV7(), TemplateID: "daily-standup", Source: templates.SourceShipped, Version: 1,
		Values: map[string]any{}, AppliedAt: time.Now(), Parts: []applying.AppliedPart{},
	}
	if err := s.Insert(t.Context(), a, templates.AppliedEvent{AppliedID: a.ID}); err != nil {
		t.Fatal(err)
	}
	if woken != 1 {
		t.Errorf("woken %d", woken)
	}
}

func TestTheStoreHoldsTheWrittenContract(t *testing.T) {
	templatestest.WrittenContract(t, func(t *testing.T) templatestest.WrittenStore {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	})
}

// Two templates written at once for the last place: the second waits for
// the first and is refused. Without the lock neither would wait, and
// AwaitLockWait fails.
func TestTheLastPlaceIsTakenOnce(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	ada := uuid.NewV7()
	limits := templates.Limits{PerPerson: 1, Workspace: 1}
	written := func() templates.Written {
		return templates.Written{ID: uuid.NewV7(), Scope: templates.ScopePerson, AuthorID: ada, Version: 1, Definition: []byte("{}"),
			Texts: map[string]templates.Texts{}, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	}
	second := make(chan error, 1)
	err := pool.InTx(t.Context(), func(ctx context.Context) error {
		if err := s.InsertWritten(ctx, written(), limits, templates.ChangedEvent{}); err != nil {
			return err
		}
		go func() { second <- s.InsertWritten(t.Context(), written(), limits, templates.ChangedEvent{}) }()
		testdb.AwaitLockWait(t, pool, 1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-second; !errors.Is(err, templates.ErrLimit) {
		t.Errorf("the second: %v", err)
	}
}
