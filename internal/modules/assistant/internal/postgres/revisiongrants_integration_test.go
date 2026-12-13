// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// 00020: a revision's grant that holds what the revision reads in its
// contexts becomes a command's grant with those as its draft contexts; a
// mention's grant stays a mention's.
func TestARevisionGrantOfTheOldFormGetsTheNewOne(t *testing.T) {
	pool, name := testdb.New(t)
	owner := testdb.Pool(t, name, "postgres")
	ctx := t.Context()
	grant := func(contexts string) uuid.UUID {
		t.Helper()
		id := uuid.NewV7()
		_, err := owner.Pool().Exec(ctx, `INSERT INTO assistant.run_tool_grants
			(run_id, requested_by, assistant_id, contexts, created_at, expires_at)
			VALUES ($1, uuidv7(), uuidv7(), $2::text[], now(), now() + interval '1 hour')`, id, contexts)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	revision, mention := grant("{calendar,conversation}"), grant("{mentions}")
	up, err := fs.ReadFile(postgres.Migrations(), "00020_revision_grants.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(up), "-- +goose Up")
	if _, err := owner.Pool().Exec(ctx, body); err != nil {
		t.Fatal(err)
	}
	store := postgres.NewStore(pool)
	got, err := store.ToolGrant(ctx, revision)
	if err != nil || got.Place != runs.PlaceCommand || !slices.Equal(got.DraftContexts, []string{"calendar", "conversation"}) {
		t.Errorf("the revision's grant: %+v, %v", got, err)
	}
	got, err = store.ToolGrant(ctx, mention)
	if err != nil || got.Place != runs.PlaceMentions || len(got.DraftContexts) != 0 {
		t.Errorf("the mention's grant: %+v, %v", got, err)
	}
}
