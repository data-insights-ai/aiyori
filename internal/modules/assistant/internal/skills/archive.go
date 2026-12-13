// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"path"
	"strings"
)

// Unpack reads a zip archive (a .zip or .skill file) into files, within
// MaxFiles and MaxSize however much its entries claim. Folders, and the
// files macOS adds (__MACOSX/, .DS_Store), are left out.
func Unpack(archive []byte) ([]File, error) {
	r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, invalid(ReasonArchive, "")
	}
	var files []File
	size := 0
	for _, entry := range r.File {
		if skipped(entry) {
			continue
		}
		if len(files) == MaxFiles {
			return nil, invalid(ReasonTooLarge, "files")
		}
		content, err := read(entry, MaxSize-size)
		if err != nil {
			return nil, err
		}
		size += len(content)
		files = append(files, File{Path: entry.Name, Content: content})
	}
	return files, nil
}

func skipped(entry *zip.File) bool {
	name := entry.Name
	return entry.FileInfo().IsDir() || strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store"
}

// read is an entry's content, refused when it holds more than room bytes.
func read(entry *zip.File, room int) ([]byte, error) {
	rc, err := entry.Open()
	if err != nil {
		return nil, invalid(ReasonArchive, printable(entry.Name))
	}
	defer func() { _ = rc.Close() }()
	content, err := io.ReadAll(io.LimitReader(rc, int64(room)+1))
	switch {
	case err != nil:
		return nil, invalid(ReasonArchive, printable(entry.Name))
	case len(content) > room:
		return nil, invalid(ReasonTooLarge, printable(entry.Name))
	}
	return content, nil
}

// Digest pins a skill's files: SHA-256 over each path and content, in
// the order of their paths, each with its length so that no two sets of
// files share one. files must be sorted by path, as Parse returns them.
func Digest(files []File) string {
	h := sha256.New()
	var n [8]byte
	for _, f := range files {
		for _, part := range [][]byte{[]byte(f.Path), f.Content} {
			binary.BigEndian.PutUint64(n[:], uint64(len(part)))
			h.Write(n[:])
			h.Write(part)
		}
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// Body is the Markdown of SKILL.md after its frontmatter; files passed
// Parse.
func Body(files []File) string {
	for _, f := range files {
		if f.Path == skillFile {
			_, b, _ := frontmatter(f.Content)
			return b
		}
	}
	return ""
}
