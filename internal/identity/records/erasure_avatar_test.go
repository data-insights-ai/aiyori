// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"slices"
	"testing"

	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

// flakyBlobs fails its first delete, as a blob store that is briefly away.
type flakyBlobs struct {
	*membackend.Backend
	failed bool
	keys   []string
}

func (b *flakyBlobs) Put(ctx context.Context, key string, r io.Reader, meta storage.ObjectMeta) error {
	b.keys = append(b.keys, key)
	return b.Backend.Put(ctx, key, r, meta)
}

func (b *flakyBlobs) Delete(ctx context.Context, key string) error {
	if !b.failed {
		b.failed = true
		return errors.New("blob store away")
	}
	return b.Backend.Delete(ctx, key)
}

// An erasure whose avatar files could not be deleted deletes them when it
// runs again, though the account is erased already.
func TestARepeatedErasureDeletesTheAvatarItCouldNot(t *testing.T) {
	blobs := &flakyBlobs{Backend: membackend.New()}
	h := newHarness(t, identity.WithAvatars(blobs))
	ada := h.Admin()
	bob := h.Member()
	_, err := pictures.New(h.Service, h.Store).SetAvatar(h.As(bob.Token), pictures.AvatarUpload{ContentType: "image/png", Body: bytes.NewReader(grayPNG(t))})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.records.EraseAccount(h.As(ada.Token), bob.User.ID); err == nil {
		t.Fatal("a failed avatar delete went unnoticed")
	}
	if err := h.records.EraseAccount(context.Background(), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	// Its row stays disabled, which chat hears for its direct conversations.
	if !slices.ContainsFunc(h.Store.Events(), func(e identity.Event) bool {
		return e.Type == identity.AccountDisabled && e.UserID == bob.User.ID
	}) {
		t.Error("the erasure told nobody that bob is gone")
	}
	for _, key := range slices.Compact(slices.Sorted(slices.Values(blobs.keys))) {
		if ok, _ := blobs.Exists(t.Context(), key); ok {
			t.Errorf("avatar file %s is left", key)
		}
	}
}

// grayPNG is a small PNG an avatar is made of.
func grayPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 10, 20))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
