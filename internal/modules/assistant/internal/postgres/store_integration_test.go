// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Every query against the real schema, as the app login: the grants the
// store needs, and the version that refuses a write on a stale read.
func TestSettingsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() {})))
	ctx := t.Context()
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	in := assistant.Settings{AssistantID: uuid.NewV7(), Provider: "anthropic", Model: "claude-sonnet-5-5", Instructions: "Be brief.", UpdatedAt: at, Version: 1}
	if err := store.InsertSettings(ctx, in); err != nil {
		t.Fatal(err)
	}
	got, err := store.Settings(ctx, in.AssistantID)
	if err != nil || got.Provider != in.Provider || got.Model != in.Model || got.Instructions != in.Instructions || !got.UpdatedAt.Equal(at) || got.Version != 1 {
		t.Fatalf("read %+v, %v", got, err)
	}
	in.Model, in.Instructions, in.UpdatedAt, in.Browser = "claude-haiku-5", "", at.Add(time.Hour), true
	if err := store.UpdateSettings(ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateSettings(ctx, in); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a second write on version 1: %v", err)
	}
	// The insert and the update told everyone signed in; the refused write did not.
	var told int
	err = pool.Pool().QueryRow(ctx, `SELECT count(*) FROM outbox.outbox_entries WHERE message_type = $1`, string(assistant.AssistantsChanged)).Scan(&told)
	if err != nil || told != 2 {
		t.Errorf("%d assistants.changed, %v", told, err)
	}
	all, err := store.AllSettings(ctx)
	if got := all[in.AssistantID]; err != nil || len(all) != 1 || got.Model != "claude-haiku-5" || got.Instructions != "" || got.Version != 2 || !got.Browser {
		t.Errorf("all %+v, %v", all, err)
	}
	// A limit to no connector is not none; neither counts a version.
	only := uuid.NewV7()
	for _, l := range []assistant.ConnectorLimit{{Limited: true}, {Limited: true, Connectors: []uuid.UUID{only}}, {}} {
		if err := store.SetConnectorLimit(ctx, in.AssistantID, l); err != nil {
			t.Fatal(err)
		}
		got, err := store.Settings(ctx, in.AssistantID)
		if err != nil || got.Connectors.Limited != l.Limited || len(got.Connectors.Connectors) != len(l.Connectors) || got.Version != 2 {
			t.Errorf("limit %+v read as %+v, %v", l, got.Connectors, err)
		}
	}
	if err := store.DeleteSettings(ctx, in.AssistantID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Settings(ctx, in.AssistantID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
	if err := store.UpdateSettings(ctx, in); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("update of none: %v", err)
	}
}

// One default per owner, the organization's (nil owner) included, and
// marking another replaces the one before.
func TestDefaultsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool)
	ctx := t.Context()
	person := uuid.NewV7()
	var ids [3]uuid.UUID
	for i := range ids {
		ids[i] = uuid.NewV7()
		err := store.InsertSettings(ctx, assistant.Settings{AssistantID: ids[i], Provider: "anthropic", Model: "claude-sonnet-5-5", UpdatedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
	}
	steps := []struct {
		id        uuid.UUID
		owner     *uuid.UUID
		isDefault bool
	}{{ids[0], &person, true}, {ids[1], &person, true}, {ids[2], nil, true}, {ids[2], nil, false}, {ids[2], nil, true}}
	for _, s := range steps {
		if err := store.SetDefault(ctx, s.id, s.owner, s.isDefault); err != nil {
			t.Fatal(err)
		}
	}
	all, err := store.AllSettings(ctx)
	if err != nil || all[ids[0]].Default || !all[ids[1]].Default || !all[ids[2]].Default {
		t.Errorf("defaults %+v, %v", all, err)
	}
	if got, err := store.Settings(ctx, ids[1]); err != nil || !got.Default {
		t.Errorf("one %+v, %v", got, err)
	}
}
