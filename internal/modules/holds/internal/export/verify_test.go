// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

// entry is one entry of a crafted archive: its header and bytes.
type entry struct {
	name    string
	content string
	mode    fs.FileMode
}

// crafted is an archive of entries whose manifest, signed by signer,
// lists listed; change edits the manifest before signing.
func crafted(t *testing.T, signer export.Signer, entries []entry, listed []entry, change func(*export.Manifest)) []byte {
	t.Helper()
	m := export.Manifest{Format: export.Format, KeyID: signer.KeyID(), Algorithm: export.Algorithm}
	for _, e := range listed {
		sum := sha256.Sum256([]byte(e.content))
		m.Files = append(m.Files, export.File{Path: e.name, Size: int64(len(e.content)), SHA256: hex.EncodeToString(sum[:])})
	}
	if change != nil {
		change(&m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	all := append(entries, entry{name: export.ManifestName, content: string(raw)}, entry{name: export.SignatureName, content: string(signer.Sign(raw))})
	for _, e := range all {
		h := &zip.FileHeader{Name: e.name, Method: zip.Store}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if e.content == "" {
			continue // a directory, a name ending in "/" included, takes no bytes
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A crafted archive verifies as the writer's does when it holds exactly
// what its signed manifest lists, and fails for each way of holding more
// or other: a repeated name, an unlisted entry, an unsafe name, a
// directory or link, a size other than the manifest's, a manifest naming
// another key than the one given.
func TestVerifyRefusesWhatTheManifestDoesNotCover(t *testing.T) {
	signer := export.NewSigner("integration secret")
	terms := entry{name: "files/a/terms.txt", content: "the terms"}
	other := entry{name: "files/a/terms.txt", content: "other terms"}
	if err := verify(crafted(t, signer, []entry{terms}, []entry{terms}, nil), signer); err != nil {
		t.Fatalf("an archive of what its manifest lists: %v", err)
	}
	for name, c := range map[string]struct {
		entries, listed []entry
		change          func(*export.Manifest)
	}{
		"a repeated name":   {entries: []entry{terms, other}, listed: []entry{terms, terms}},
		"a repeated copy":   {entries: []entry{terms, other}, listed: []entry{terms}},
		"an unlisted entry": {entries: []entry{terms, {name: "extra.txt", content: "x"}}, listed: []entry{terms}},
		"a directory":       {entries: []entry{terms, {name: "files/b", mode: fs.ModeDir | 0o755}}, listed: []entry{terms, {name: "files/b"}}},
		"a symlink": {
			entries: []entry{{name: "files/a/terms.txt", content: "/etc/passwd", mode: fs.ModeSymlink | 0o777}},
			listed:  []entry{{name: "files/a/terms.txt", content: "/etc/passwd"}},
		},
		"another size":       {entries: []entry{terms}, listed: []entry{terms}, change: func(m *export.Manifest) { m.Files[0].Size++ }},
		"another key named":  {entries: []entry{terms}, listed: []entry{terms}, change: func(m *export.Manifest) { m.KeyID = "0123456789abcdef" }},
		"a listed signature": {entries: []entry{terms}, listed: []entry{terms, {name: export.SignatureName}}},
	} {
		if err := verify(crafted(t, signer, c.entries, c.listed, c.change), signer); !errors.Is(err, export.ErrNotVerified) {
			t.Errorf("%s verifies: %v", name, err)
		}
	}
	for _, unsafe := range []string{"/etc/passwd", "../evil", "files/../../evil", `files\evil`, "C:evil", "a\x00b", "a//b", "./a", "files/a/"} {
		e := entry{name: unsafe, content: "x"}
		if unsafe[len(unsafe)-1] == '/' {
			e.content = "" // zip takes a trailing "/" for a directory
		}
		if err := verify(crafted(t, signer, []entry{e}, []entry{e}, nil), signer); !errors.Is(err, export.ErrNotVerified) {
			t.Errorf("the name %q verifies: %v", unsafe, err)
		}
	}
}

// The names the writer uses pass the check Verify applies, whatever a
// file was called.
func TestTheWritersNamesAreSafe(t *testing.T) {
	for _, name := range []string{"../../etc/passwd", `C:\boot.ini`, "a\x00b.txt", "..", "/", "terms.txt"} {
		if err := export.CheckName("files/0193/" + export.SafeName(name)); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}
