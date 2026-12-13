// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// Expiry, retention and erasure of workspaces leave what a legal hold
// keeps: a held channel's workspace and files, and those written for a
// held custodian; without a hold they take everything.
func TestWorkspaceRemovalsKeepWhatLegalHoldsCoverAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	scope := records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}
	w := postgres.NewWorkspaces(pool, func(context.Context) (records.HeldScope, error) { return scope, nil })
	ctx, long := t.Context(), time.Now().Add(-48*time.Hour)
	channel, custodian, writer := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	file := func(in, by uuid.UUID, name string) uuid.UUID {
		id, err := w.Open(ctx, workfiles.Conversation{ChannelID: in}, long)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Change(ctx, id, func([]workfiles.Stored) (workfiles.Change, error) {
			return workfiles.Change{Put: []workfiles.Stored{{Path: name, Size: 1, Blob: name, WrittenBy: by, UpdatedAt: long}}}, nil
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	inChannel, byHeld, free := file(channel, writer, "a"), file(uuid.NewV7(), custodian, "b"), file(uuid.NewV7(), writer, "c")
	scope = records.HeldScope{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{custodian}}

	if got, err := w.Expired(ctx, time.Now()); err != nil || !slices.Equal(got, []uuid.UUID{free}) {
		t.Errorf("expired: %v %v", got, err)
	}
	for _, id := range []uuid.UUID{inChannel, byHeld} {
		if _, deleted, err := w.Expire(ctx, id, time.Now()); err != nil || deleted {
			t.Errorf("a held workspace expired: %v %v", deleted, err)
		}
	}
	if blobs, err := w.ExpireFiles(ctx, records.Expiry{Before: time.Now()}); err != nil || !slices.Equal(blobs, []string{"c"}) {
		t.Errorf("retention: %v %v", blobs, err)
	}
	for _, person := range []uuid.UUID{writer, custodian} {
		if blobs, err := w.EraseWrittenBy(ctx, person); err != nil || len(blobs) != 0 {
			t.Errorf("erasure of %v: %v %v", person, blobs, err)
		}
	}
	scope = records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}
	if blobs, err := w.EraseWrittenBy(ctx, writer); err != nil || !slices.Equal(blobs, []string{"a"}) {
		t.Errorf("erasure without a hold: %v %v", blobs, err)
	}
	if _, deleted, err := w.Expire(ctx, byHeld, time.Now()); err != nil || !deleted {
		t.Errorf("released: %v %v", deleted, err)
	}
}

// A change in a held channel keeps the version it replaces, with its
// blob named for the purge and in the writer's export; a release deletes
// it, and the workspace may expire again.
func TestAChangeUnderALegalHoldKeepsTheOldVersionAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	scope := records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}
	w := postgres.NewWorkspaces(pool, func(context.Context) (records.HeldScope, error) { return scope, nil })
	ctx, long, channel, writer := t.Context(), time.Now().Add(-48*time.Hour), uuid.NewV7(), uuid.NewV7()
	id, err := w.Open(ctx, workfiles.Conversation{ChannelID: channel}, long)
	if err != nil {
		t.Fatal(err)
	}
	put := func(blob string) workfiles.Change {
		t.Helper()
		done, err := w.Change(ctx, id, func([]workfiles.Stored) (workfiles.Change, error) {
			return workfiles.Change{Put: []workfiles.Stored{{Path: "plan.md", Size: 1, Blob: blob, WrittenBy: writer, UpdatedAt: long}}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	put("first")
	scope.Channels = []uuid.UUID{channel}
	if done := put("second"); len(done.Replaced) != 0 {
		t.Errorf("a held version was named for deletion: %v", done.Replaced)
	}
	if named, err := w.Named(ctx, []string{"first", "second", "gone"}); err != nil || len(named) != 2 {
		t.Errorf("named: %v %v", named, err)
	}
	if files, err := w.WrittenBy(ctx, writer); err != nil || len(files) != 2 {
		t.Errorf("export: %+v %v", files, err)
	}
	if n, err := w.ReleaseKept(ctx); err != nil || n != 0 {
		t.Errorf("released under the hold: %d %v", n, err)
	}
	scope.Channels = []uuid.UUID{}
	if got, err := w.Expired(ctx, time.Now()); err != nil || len(got) != 0 {
		t.Errorf("a workspace with a kept version expired: %v %v", got, err)
	}
	if n, err := w.ReleaseKept(ctx); err != nil || n != 1 {
		t.Errorf("released: %d %v", n, err)
	}
	if named, err := w.Named(ctx, []string{"first"}); err != nil || len(named) != 0 {
		t.Errorf("the released blob is still named: %v %v", named, err)
	}
	if got, err := w.Expired(ctx, time.Now()); err != nil || !slices.Equal(got, []uuid.UUID{id}) {
		t.Errorf("expired after the release: %v %v", got, err)
	}
}
