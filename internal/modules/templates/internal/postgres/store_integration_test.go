// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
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
