// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emoji_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// failingDeletes is a blob store whose deletes fail while fail is set.
type failingDeletes struct {
	*membackend.Backend
	fail bool
}

func (f *failingDeletes) Delete(ctx context.Context, key string) error {
	if f.fail {
		return errors.New("store down")
	}
	return f.Backend.Delete(ctx, key)
}

// purgeLater purges a day after the blobs were stored, as the in-memory
// store stamps them with the real time.
func (h *harness) purgeLater(ctx context.Context) int {
	h.t.Helper()
	n, err := h.service.Purge(ctx, time.Now().Add(24*time.Hour))
	if err != nil {
		h.t.Fatalf("purge: %v", err)
	}
	return n
}

func TestADeleteWhoseImagesStayIsDoneAndThePurgeRemovesThem(t *testing.T) {
	h := newHarness(t)
	blobs := &failingDeletes{Backend: h.blobs}
	h.build(blobs)
	ada, _ := h.member()
	gone := h.addEmoji(ada, "gone", gifOf(t, 16, 2))
	h.addEmoji(ada, "kept", pngOf(t, 16, 16))

	blobs.fail = true
	if err := h.service.Delete(ada, "gone"); err != nil {
		t.Fatalf("a committed delete reported %v", err)
	}
	if _, _, _, err := h.service.Image(ada, gone.Name, false); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("deleted emoji still served: %v", err)
	}
	if h.blobs.Len() != 3 {
		t.Fatalf("%d blobs, want the image and still left and the kept one", h.blobs.Len())
	}
	blobs.fail = false
	if n := h.purgeLater(ada); n != 2 {
		t.Errorf("purged %d, want the image and its still", n)
	}
	if _, _, rc, err := h.service.Image(ada, "kept", false); err != nil {
		t.Errorf("the kept emoji's image: %v", err)
	} else {
		_ = rc.Close()
	}
}

func TestThePurgeRemovesImagesOfAnAddThatNeverInserted(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.member()
	orphan := "emoji/" + uuid.New().String() + "/image"
	if err := h.blobs.Put(ada, orphan, bytes.NewReader(pngOf(t, 8, 8)), storage.ObjectMeta{ContentType: "image/png"}); err != nil {
		t.Fatal(err)
	}
	// Within the age the image may belong to an add in progress.
	if n, err := h.service.Purge(ada, time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Errorf("fresh orphan: purged %d, %v", n, err)
	}
	if n := h.purgeLater(ada); n != 1 {
		t.Errorf("purged %d, want the orphan", n)
	}
	if h.blobs.Len() != 0 {
		t.Errorf("%d blobs left", h.blobs.Len())
	}
}
