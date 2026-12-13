// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emoji_test

import (
	"bytes"
	"io"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/bds421/rho-kit/infra/v2/storage/encryption"
	"github.com/bds421/rho-kit/infra/v2/storage/localbackend"
)

// files counts the regular files under dir.
func files(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// On disk, encrypted as in production (internal/app/settings/storage.go), an
// animated emoji keeps its image and its still, and both go with it.
func TestAnAnimatedEmojiIsStoredOnDiskWithItsStill(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	backend, err := localbackend.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	h.build(encryption.New(backend, encryption.StaticKey(bytes.Repeat([]byte{7}, 32))))
	ada, _ := h.member()
	data := gifOf(t, 16, 3)
	e := h.addEmoji(ada, "party", data)
	for still, want := range map[bool]string{false: "image/gif", true: "image/png"} {
		_, contentType, body, err := h.service.Image(ada, e.Name, still)
		if err != nil {
			t.Fatalf("still %v: %v", still, err)
		}
		got, err := io.ReadAll(body)
		_ = body.Close()
		if err != nil || contentType != want || len(got) == 0 || !still && !bytes.Equal(got, data) {
			t.Errorf("still %v: %s, %d bytes, %v", still, contentType, len(got), err)
		}
	}
	if n := files(t, dir); n != 2 {
		t.Errorf("%d files, want the image and its still", n)
	}
	if err := h.service.Delete(ada, e.Name); err != nil {
		t.Fatal(err)
	}
	if n := files(t, dir); n != 0 {
		t.Errorf("%d files left after the delete", n)
	}
}
