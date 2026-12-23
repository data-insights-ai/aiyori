// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

// craftedArchive is a secrets.tar.gz as someone who may write the backup
// store could seal it: entries with any type, a link's target in
// Linkname.
func craftedArchive(t *testing.T, entries ...*tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		h := *entry // the caller's tests share theirs
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len("crafted"))
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte("crafted")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A part with a link, as the secrets directory or among them, or with
// anything else than regular files in secrets/, is refused: the host's
// secrets stay, nothing is moved aside or left behind, and the link's
// target is untouched.
func TestRestoreSecretsRefusesACraftedPart(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	target := filepath.Join(outside, "target")
	writeFile(t, target, "outside")
	dir := &tar.Header{Name: "secrets/", Typeflag: tar.TypeDir, Mode: 0o700}
	file := &tar.Header{Name: "secrets/secrets_kek", Typeflag: tar.TypeReg, Mode: 0o644}
	for name, part := range map[string][]*tar.Header{
		"a link among them":  {dir, file, {Name: "secrets/storage_encryption_key", Typeflag: tar.TypeSymlink, Linkname: target}},
		"a linked directory": {{Name: "secrets", Typeflag: tar.TypeSymlink, Linkname: outside}},
		"a hard link":        {dir, file, {Name: "secrets/audit_chain_key", Typeflag: tar.TypeLink, Linkname: "secrets/secrets_kek"}},
		"a nested directory": {dir, file, {Name: "secrets/sub/", Typeflag: tar.TypeDir, Mode: 0o700}},
		"a named pipe":       {dir, file, {Name: "secrets/x", Typeflag: tar.TypeFifo, Mode: 0o644}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host := map[string]string{"secrets_kek": "new"}
			state, printed, err := restoreSecrets(t, sealed(craftedArchive(t, part...)), host)
			if err == nil {
				t.Fatalf("restored a crafted part:\n%s", printed)
			}
			info, lerr := os.Lstat(filepath.Join(state, "secrets"))
			if lerr != nil || !info.IsDir() {
				t.Fatalf("the host's secrets are no directory: %v, %v", info, lerr)
			}
			if got := secretsIn(t, filepath.Join(state, "secrets")); !maps.Equal(got, host) {
				t.Errorf("the host's secrets became %v", got)
			}
			if a := asides(t, state); len(a) != 0 {
				t.Errorf("left %v", a)
			}
			assertFile(t, target, "outside")
		})
	}
	// Onto a host without secrets, a linked directory installs nothing.
	state, printed, err := restoreSecrets(t, sealed(craftedArchive(t, &tar.Header{Name: "secrets", Typeflag: tar.TypeSymlink, Linkname: outside})), nil)
	if _, lerr := os.Lstat(filepath.Join(state, "secrets")); err == nil || lerr == nil {
		t.Errorf("installed a crafted part on an empty host: %v\n%s", err, printed)
	}
}
