// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// holding is a store with one file in each of three conversations, all
// unused and written long ago: one in a held channel, one written for a
// held custodian, one held by nothing.
type holding struct {
	s                       *workfiles.Service
	store                   *assistanttest.Workspaces
	blobs                   *membackend.Backend
	channel, custodian      uuid.UUID
	writer                  uuid.UUID
	inChannel, byHeld, free string
}

func newHolding(t *testing.T) holding {
	t.Helper()
	now := time.Now()
	h := holding{store: assistanttest.NewWorkspaces(), blobs: membackend.New(), channel: uuid.NewV7(), custodian: uuid.NewV7()}
	h.s = workfiles.NewService(workfiles.Ports{Store: h.store, Blobs: h.blobs, Now: func() time.Time { return now }},
		workfiles.Bounds{MaxBytes: 1 << 20, TTL: 24 * time.Hour})
	file := func(channel, by uuid.UUID) string {
		id, err := h.store.Open(t.Context(), workfiles.Conversation{ChannelID: channel}, now.Add(-48*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		blob := "assistant-workspaces/" + id.String() + "/f"
		put(t, h.blobs, blob)
		if _, err := h.store.Change(t.Context(), id, func([]workfiles.Stored) (workfiles.Change, error) {
			return workfiles.Change{Put: []workfiles.Stored{{Path: "f.txt", Size: 1, Blob: blob, WrittenBy: by, UpdatedAt: now.Add(-48 * time.Hour)}}}, nil
		}); err != nil {
			t.Fatal(err)
		}
		return blob
	}
	h.writer = uuid.NewV7()
	h.inChannel, h.byHeld, h.free = file(h.channel, h.writer), file(uuid.NewV7(), h.custodian), file(uuid.NewV7(), h.writer)
	h.store.Hold(records.HeldScope{Channels: []uuid.UUID{h.channel}, Custodians: []uuid.UUID{h.custodian}})
	return h
}

func (h holding) kept(t *testing.T) (inChannel, byHeld, free bool) {
	t.Helper()
	return exists(t, h.blobs, h.inChannel), exists(t, h.blobs, h.byHeld), exists(t, h.blobs, h.free)
}

// The round leaves a workspace in a held channel, or with a file written
// for a held custodian, however long unused.
func TestTheRoundKeepsWorkspacesALegalHoldCovers(t *testing.T) {
	h := newHolding(t)
	if _, err := h.s.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a, b, c := h.kept(t); !a || !b || c {
		t.Errorf("held channel %v, held custodian %v, free %v", a, b, c)
	}
}

// Retention leaves files a legal hold covers.
func TestRetentionKeepsWorkspaceFilesALegalHoldCovers(t *testing.T) {
	h := newHolding(t)
	if n, err := h.s.ExpireFiles(t.Context(), records.Expiry{Before: time.Now()}); err != nil || n != 1 {
		t.Fatalf("expired %d: %v", n, err)
	}
	if a, b, c := h.kept(t); !a || !b || c {
		t.Errorf("held channel %v, held custodian %v, free %v", a, b, c)
	}
}

// A custodian's erasure leaves their files, and anyone's erasure leaves
// files in a held channel.
func TestErasureKeepsWorkspaceFilesALegalHoldCovers(t *testing.T) {
	h := newHolding(t)
	if err := h.s.EraseFilesOf(t.Context(), h.custodian); err != nil {
		t.Fatal(err)
	}
	files, err := h.store.WrittenBy(t.Context(), h.custodian)
	if err != nil || len(files) != 1 {
		t.Fatalf("the custodian's files: %v %v", files, err)
	}
	if err := h.s.EraseFilesOf(t.Context(), h.writer); err != nil {
		t.Fatal(err)
	}
	if a, b, c := h.kept(t); !a || !b || c {
		t.Errorf("held channel %v, held custodian %v, free %v", a, b, c)
	}
}
