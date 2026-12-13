// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"bytes"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bds421/rho-kit/infra/v2/storage"
)

func TestTheDiskStoreKeepsFilesEncrypted(t *testing.T) {
	setStorageEnv(t, map[string]string{"UPLOAD_MAX_AGE": "90s"})
	cfg, err := LoadStorage(StorageKeyed)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.uploadMaxAge != 90*time.Second || cfg.purgeEvery != 10*time.Minute {
		t.Errorf("ages %v, %v", cfg.uploadMaxAge, cfg.purgeEvery)
	}
	blobs, err := cfg.BlobStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	secret := []byte(strings.Repeat("the quarterly numbers ", 50))
	if err := blobs.Put(t.Context(), "attachments/a", bytes.NewReader(secret), storage.ObjectMeta{}); err != nil {
		t.Fatal(err)
	}
	onDisk, err := os.ReadFile(filepath.Join(cfg.Dir, "attachments", "a"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(onDisk, []byte("quarterly")) {
		t.Error("the file is stored in the clear")
	}
	body, _, err := blobs.Get(t.Context(), "attachments/a")
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close() //nolint:errcheck // read-only
	if got, _ := io.ReadAll(body); !bytes.Equal(got, secret) {
		t.Error("the file does not come back as stored")
	}
}

// setStorageEnv is the storage's environment with overrides.
func setStorageEnv(t *testing.T, overrides map[string]string) {
	t.Helper()
	// Built here, so no key-like literal sits in the repository.
	env := map[string]string{"STORAGE_ENCRYPTION_KEY": strings.Repeat("0f", 32), "STORAGE_DIR": t.TempDir()}
	maps.Copy(env, overrides)
	for k, v := range env {
		t.Setenv(k, v)
	}
}

// A write on disk that died leaves its temporary file; the purge removes
// it once it has gone unwritten for staleTemporaryAge, and keeps a live
// one and the stored files. On S3 there is nothing to remove.
func TestThePurgeRemovesACrashedWritesTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	crashed := write("imports/run/.tmp-archive", staleTemporaryAge+time.Minute)
	live := write("imports/run/.tmp-live", time.Minute)
	stored := write("imports/run/archive", 2*staleTemporaryAge)

	removed, err := Storage{kind: "disk", Dir: dir}.removeStaleTemporaries(t.Context())
	if err != nil || removed != 1 {
		t.Fatalf("removed %d, %v", removed, err)
	}
	if _, err := os.Stat(crashed); !os.IsNotExist(err) {
		t.Errorf("the crashed write's file is still there: %v", err)
	}
	for _, kept := range []string{live, stored} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s: %v", kept, err)
		}
	}
	if removed, err := (Storage{kind: "s3"}).removeStaleTemporaries(t.Context()); removed != 0 || err != nil {
		t.Errorf("S3: %d, %v", removed, err)
	}
}
