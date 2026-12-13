// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetingstest

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// Opener opens an empty meetings.Store for a test.
type Opener func(t *testing.T) meetings.Store

// StoreContract is what every meetings.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open Opener) {
	t.Run("apps: put, listed, removed once no feed uses them", func(t *testing.T) { apps(t, open) })
	t.Run("feeds: stored as inserted, listed by id, updated, refreshed, refused once", func(t *testing.T) { feeds(t, open) })
	t.Run("imports: queued once, claimed due first, finished under the lease, pruned", func(t *testing.T) { imports(t, open) })
	t.Run("calls: one per space, found, due, deleted with their imports", func(t *testing.T) { calls(t, open) })
	t.Run("call imports: queued once, claimed, finished under the lease", func(t *testing.T) { callImports(t, open) })
	t.Run("events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open) })
}

// at is a time the database keeps exactly: microseconds, UTC.
var at = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func newApp(tool meetings.Tool) meetings.App {
	return meetings.App{Tool: tool, ClientID: "client", Sealed: []byte("test sealed secrets"), UpdatedBy: uuid.NewV7(), UpdatedAt: at}
}

func putApp(t *testing.T, s meetings.Store, tool meetings.Tool) {
	t.Helper()
	if err := s.PutApp(t.Context(), newApp(tool)); err != nil {
		t.Fatal(err)
	}
}

func newFeed(channel uuid.UUID, user string) meetings.Feed {
	expires := at.Add(time.Hour)
	return meetings.Feed{
		ID: uuid.NewV7(), ChannelID: channel, Tool: meetings.ToolZoom, AccountID: uuid.NewV7(), AssistantID: uuid.NewV7(), MeetingID: "85746065432",
		RemoteUserID: user, Sealed: []byte("test sealed tokens"), ExpiresAt: &expires, RefreshedAt: at, CreatedBy: uuid.NewV7(), CreatedAt: at,
	}
}

func insertFeed(t *testing.T, s meetings.Store, fs ...meetings.Feed) {
	t.Helper()
	for _, f := range fs {
		if err := s.InsertFeed(t.Context(), f); err != nil {
			t.Fatal(err)
		}
	}
}

func sameTime(a, b *time.Time) bool {
	return (a == nil) == (b == nil) && (a == nil || a.Equal(*b))
}

func ids[T any](list []T, id func(T) uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, v := range list {
		out[i] = id(v)
	}
	return out
}

func feedID(f meetings.Feed) uuid.UUID { return f.ID }

func apps(t *testing.T, open Opener) {
	s := open(t)
	ctx := t.Context()
	if _, err := s.App(ctx, meetings.ToolZoom); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("an app not set up: %v", err)
	}
	if err := s.DeleteApp(ctx, meetings.ToolZoom); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("removing an app not set up: %v", err)
	}
	zoom := newApp(meetings.ToolZoom)
	if err := s.PutApp(ctx, zoom); err != nil {
		t.Fatal(err)
	}
	list, err := s.Apps(ctx)
	if err != nil || len(list) != 1 || list[0].Tool != meetings.ToolZoom {
		t.Fatalf("the apps: %+v, %v", list, err)
	}
	got := list[0]
	if got.ClientID != zoom.ClientID || !bytes.Equal(got.Sealed, zoom.Sealed) || got.UpdatedBy != zoom.UpdatedBy || !got.UpdatedAt.Equal(at) {
		t.Errorf("zoom as put: %+v", got)
	}
	callSettings(t, s)
	appRemoved(t, s)
}

// callSettings: put, read, the first account stays through a put of new
// settings, and they go.
func callSettings(t *testing.T, s meetings.Store) {
	ctx := t.Context()
	if _, err := s.CallSettings(ctx, meetings.ToolGoogle); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("settings not set: %v", err)
	}
	if _, err := s.SetCallAccount(ctx, meetings.ToolGoogle, uuid.NewV7()); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("the account of settings not set: %v", err)
	}
	c := meetings.CallSettings{
		Tool: meetings.ToolGoogle, Push: meetings.Push{Topic: "projects/aiyori-test/topics/meet", Account: "push@aiyori-test.iam.gserviceaccount.com"},
		UpdatedBy: uuid.NewV7(), UpdatedAt: at,
	}
	if err := s.PutCallSettings(ctx, c); err != nil {
		t.Fatal(err)
	}
	first := uuid.NewV7()
	for _, id := range []uuid.UUID{first, uuid.NewV7()} {
		if got, err := s.SetCallAccount(ctx, meetings.ToolGoogle, id); err != nil || got != first {
			t.Fatalf("the account: %v, %v", got, err)
		}
	}
	c.Push, c.UpdatedAt = meetings.Push{}, at.Add(time.Hour)
	if err := s.PutCallSettings(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, err := s.CallSettings(ctx, meetings.ToolGoogle)
	if err != nil || got.Push != (meetings.Push{}) || got.UpdatedBy != c.UpdatedBy || !got.UpdatedAt.Equal(c.UpdatedAt) || got.AccountID != first {
		t.Errorf("put again: %+v, %v", got, err)
	}
	if err := s.DeleteCallSettings(ctx, meetings.ToolGoogle); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CallSettings(ctx, meetings.ToolGoogle); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("settings deleted: %v", err)
	}
}

// appRemoved: not while a feed uses the tool, and a feed needs its
// tool's app.
func appRemoved(t *testing.T, s meetings.Store) {
	ctx := t.Context()
	insertFeed(t, s, newFeed(uuid.NewV7(), "host-1"))
	if err := s.DeleteApp(ctx, meetings.ToolZoom); !errors.Is(err, meetings.ErrConflict) {
		t.Errorf("a tool a feed uses: %v", err)
	}
	f := newFeed(uuid.NewV7(), "host-1")
	f.Tool = meetings.ToolGoogle
	if err := s.InsertFeed(ctx, f); err == nil {
		t.Error("a feed of a tool not set up was stored")
	}
}

func transactions(t *testing.T, open Opener) {
	s := open(t)
	ctx := t.Context()
	if err := s.Emit(ctx, meetings.AppsChanged()); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	boom := errors.New("boom")
	err := s.InTx(ctx, func(ctx context.Context, tx meetings.Store) error {
		if err := tx.PutApp(ctx, newApp(meetings.ToolZoom)); err != nil {
			return err
		}
		if err := tx.Emit(ctx, meetings.AppsChanged()); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.App(ctx, meetings.ToolZoom); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("the failed transaction's app: %v", err)
	}
	err = s.InTx(ctx, func(ctx context.Context, tx meetings.Store) error {
		if err := tx.PutApp(ctx, newApp(meetings.ToolZoom)); err != nil {
			return err
		}
		return tx.Emit(ctx, meetings.AppsChanged())
	})
	if _, getErr := s.App(ctx, meetings.ToolZoom); err != nil || getErr != nil {
		t.Errorf("a transaction that succeeds: %v, %v", err, getErr)
	}
}
