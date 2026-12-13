// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

func put(t *testing.T, blobs *membackend.Backend, key string) {
	t.Helper()
	if err := blobs.Put(t.Context(), key, bytes.NewReader([]byte("x")), storage.ObjectMeta{Size: 1}); err != nil {
		t.Fatal(err)
	}
}

func exists(t *testing.T, blobs *membackend.Backend, key string) bool {
	t.Helper()
	body, _, err := blobs.Get(t.Context(), key)
	if err == nil {
		_ = body.Close()
	}
	return err == nil
}

// The round deletes workspaces unused for the TTL with their bytes, and
// bytes no file names once they are older than a change takes: those of
// a change that stopped between storing them and committing its rows.
// Bytes a file names, fresh ones of a change in progress and anything
// outside the workspaces' prefix stay.
func TestTheRoundDeletesExpiredWorkspacesAndLeftOverBytes(t *testing.T) {
	store, blobs := assistanttest.NewWorkspaces(), membackend.New()
	now := time.Now()
	clock := func() time.Time { return now }
	s := workfiles.NewService(workfiles.Ports{Store: store, Blobs: blobs, Now: clock}, workfiles.Bounds{MaxBytes: 1 << 20, TTL: 24 * time.Hour})

	used, err := store.Open(t.Context(), workfiles.Conversation{ChannelID: uuid.NewV7()}, now)
	if err != nil {
		t.Fatal(err)
	}
	kept := "assistant-workspaces/" + used.String() + "/kept"
	put(t, blobs, kept)
	if _, err := store.Change(t.Context(), used, func([]workfiles.Stored) (workfiles.Change, error) {
		return workfiles.Change{Put: []workfiles.Stored{{Path: "a.txt", Size: 1, Blob: kept}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	stale, err := store.Open(t.Context(), workfiles.Conversation{ChannelID: uuid.NewV7()}, now.Add(-48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	staleBlob := "assistant-workspaces/" + stale.String() + "/old"
	put(t, blobs, staleBlob)
	if _, err := store.Change(t.Context(), stale, func([]workfiles.Stored) (workfiles.Change, error) {
		return workfiles.Change{Put: []workfiles.Stored{{Path: "b.txt", Size: 1, Blob: staleBlob}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	leftOver, other := "assistant-workspaces/"+used.String()+"/crashed", "emoji/not-ours"
	put(t, blobs, leftOver)
	put(t, blobs, other)

	// Right after the change, the left-over bytes may be one in progress.
	if n, err := s.Sweep(t.Context()); err != nil || n != 1 || !exists(t, blobs, leftOver) || exists(t, blobs, staleBlob) {
		t.Fatalf("first round: %d %v", n, err)
	}
	now = now.Add(2 * time.Hour)
	if n, err := s.Sweep(t.Context()); err != nil || n != 1 || exists(t, blobs, leftOver) || !exists(t, blobs, kept) || !exists(t, blobs, other) {
		t.Errorf("second round: %d %v", n, err)
	}
	if _, err := store.File(t.Context(), stale, "b.txt"); !errors.Is(err, workfiles.ErrNoFile) {
		t.Errorf("the expired workspace's file: %v", err)
	}
}

// comingBack is a store whose conversation is used again right after the
// round listed it as expired, as a new answer there would.
type comingBack struct {
	*assistanttest.Workspaces
	conversation workfiles.Conversation
	at           time.Time
}

func (c comingBack) Expired(ctx context.Context, before time.Time) ([]uuid.UUID, error) {
	ids, err := c.Workspaces.Expired(ctx, before)
	if err != nil {
		return nil, err
	}
	_, err = c.Open(ctx, c.conversation, c.at)
	return ids, err
}

// A conversation that comes back while the round runs keeps its
// workspace: the round deletes a row only while it is still unused, and
// bytes only of the rows it deleted.
func TestAWorkspaceUsedAgainDuringTheRoundStays(t *testing.T) {
	inner, blobs := assistanttest.NewWorkspaces(), membackend.New()
	now := time.Now()
	conversation := workfiles.Conversation{ChannelID: uuid.NewV7()}
	id, err := inner.Open(t.Context(), conversation, now.Add(-48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	key := "assistant-workspaces/" + id.String() + "/plan"
	put(t, blobs, key)
	if _, err := inner.Change(t.Context(), id, func([]workfiles.Stored) (workfiles.Change, error) {
		return workfiles.Change{Put: []workfiles.Stored{{Path: "plan.md", Size: 1, Blob: key}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	store := comingBack{Workspaces: inner, conversation: conversation, at: now}
	s := workfiles.NewService(workfiles.Ports{Store: store, Blobs: blobs, Now: func() time.Time { return now }},
		workfiles.Bounds{MaxBytes: 1 << 20, TTL: 24 * time.Hour})
	if n, err := s.Sweep(t.Context()); err != nil || n != 0 {
		t.Fatalf("round: %d %v", n, err)
	}
	if _, err := inner.File(t.Context(), id, "plan.md"); err != nil || !exists(t, blobs, key) {
		t.Errorf("the file went: %v, bytes there %v", err, exists(t, blobs, key))
	}
}
