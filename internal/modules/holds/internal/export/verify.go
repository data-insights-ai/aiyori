// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrNotVerified is an export whose signature, hashes or entries do not
// hold.
var ErrNotVerified = errors.New("holds/export: the export does not verify")

// maxManifest bounds what Verify reads of the manifest and signature.
const maxManifest = 256 << 20

// CheckName refuses an entry name an extractor could put anywhere but
// under the export's own folder, or read as another: empty, absolute, with
// a backslash, a colon (a drive letter), a control character or NUL, an
// empty, "." or ".." segment, or not UTF-8. The writer holds its names to
// it and Verify refuses an export with another.
func CheckName(name string) error {
	bad := name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, `\:`) || !utf8.ValidString(name) ||
		strings.ContainsFunc(name, unicode.IsControl)
	for seg := range strings.SplitSeq(name, "/") {
		bad = bad || seg == "" || seg == "." || seg == ".."
	}
	if bad {
		return fmt.Errorf("%w: the unsafe name %q", ErrNotVerified, name)
	}
	return nil
}

// Verify checks an export of size bytes against pub as its recipient
// must: every entry has a safe name, is a regular file and is there once;
// the manifest's signature holds; and the manifest lists exactly the
// other entries, each with its size and hash. A repeated or unlisted
// entry, which an extractor or a review tool would unpack beside the
// hashed ones, fails it. It returns the manifest.
func Verify(r io.ReaderAt, size int64, pub ed25519.PublicKey) (Manifest, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrNotVerified, err)
	}
	entries, err := entriesOf(zr)
	if err != nil {
		return Manifest{}, err
	}
	m, err := signedManifest(entries, pub)
	if err != nil {
		return Manifest{}, err
	}
	if len(zr.File) != len(m.Files)+2 {
		return m, fmt.Errorf("%w: %d entries, the manifest lists %d", ErrNotVerified, len(zr.File)-2, len(m.Files))
	}
	listed := make(map[string]bool, len(m.Files))
	for _, f := range m.Files {
		if f.Path == ManifestName || f.Path == SignatureName || listed[f.Path] {
			return m, fmt.Errorf("%w: the manifest lists %s twice", ErrNotVerified, f.Path)
		}
		listed[f.Path] = true
		if err := checkFile(entries[f.Path], f); err != nil {
			return m, err
		}
	}
	return m, nil
}

// entriesOf are the archive's entries by name, each a regular file with a
// safe name, there once.
func entriesOf(zr *zip.Reader) (map[string]*zip.File, error) {
	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		if err := CheckName(f.Name); err != nil {
			return nil, err
		}
		if !f.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: %s is not a file", ErrNotVerified, f.Name)
		}
		if entries[f.Name] != nil {
			return nil, fmt.Errorf("%w: %s is there twice", ErrNotVerified, f.Name)
		}
		entries[f.Name] = f
	}
	return entries, nil
}

// signedManifest reads the manifest whose signature pub verifies.
func signedManifest(entries map[string]*zip.File, pub ed25519.PublicKey) (Manifest, error) {
	raw, err1 := readEntry(entries[ManifestName])
	sig, err2 := readEntry(entries[SignatureName])
	if err := errors.Join(err1, err2); err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrNotVerified, err)
	}
	if !ed25519.Verify(pub, raw, sig) {
		return Manifest{}, fmt.Errorf("%w: the signature", ErrNotVerified)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil || m.Format != Format {
		return Manifest{}, fmt.Errorf("%w: the manifest", ErrNotVerified)
	}
	if want := KeyIDOf(pub); m.KeyID != want {
		return Manifest{}, fmt.Errorf("%w: the manifest names the key %q, the key given is %q", ErrNotVerified, m.KeyID, want)
	}
	return m, nil
}

// checkFile checks one entry against the manifest: its recorded size,
// then its bytes and their hash.
func checkFile(z *zip.File, f File) error {
	if z == nil {
		return fmt.Errorf("%w: %s is missing", ErrNotVerified, f.Path)
	}
	if f.Size < 0 || z.UncompressedSize64 != uint64(f.Size) {
		return fmt.Errorf("%w: %s has another size", ErrNotVerified, f.Path)
	}
	rc, err := z.Open()
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrNotVerified, f.Path, err)
	}
	defer func() { _ = rc.Close() }()
	h := sha256.New()
	// One byte past the size tells a file that grew: a decompression bomb
	// stops there.
	n, err := io.CopyN(h, rc, f.Size+1)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	if err != nil || n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return fmt.Errorf("%w: %s", ErrNotVerified, f.Path)
	}
	return nil
}

func readEntry(f *zip.File) ([]byte, error) {
	if f == nil {
		return nil, errors.New("missing")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	var b bytes.Buffer
	_, err = io.Copy(&b, io.LimitReader(rc, maxManifest))
	return b.Bytes(), err
}
