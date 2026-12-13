// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
)

// ReadBundle reads, in the work role, the tar archive a command's
// sandbox left of its workspace, which is untrusted: only plain files
// with clean paths come back; folders are implied by them; links,
// devices and anything else are left out and counted (skipped). The api
// checks the difference the work role sends again (Service.Apply). More
// than MaxFiles files, a file over MaxFileBytes or more than maxBytes in
// all is ErrFull: the workspace then stays as it was.
func ReadBundle(archive []byte, maxBytes int64) (files []Content, skipped int, err error) {
	r := tar.NewReader(bytes.NewReader(archive))
	at := map[string]int{}
	var total int64
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return files, skipped, nil
		}
		if err != nil {
			return nil, 0, err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			skipped++
			continue
		}
		p, err := CleanPath(h.Name)
		if err != nil {
			skipped++
			continue
		}
		if total += h.Size; h.Size > MaxFileBytes || total > maxBytes {
			return nil, 0, ErrFull
		}
		content, err := io.ReadAll(io.LimitReader(r, h.Size))
		if err != nil {
			return nil, 0, err
		}
		if i, ok := at[p]; ok {
			files[i].Content = content
			continue
		}
		if len(files) >= MaxFiles {
			return nil, 0, ErrFull
		}
		at[p] = len(files)
		files = append(files, Content{Path: p, Content: content})
	}
}

// Diff is what turns before into after: the files new or changed, and
// the paths no longer there.
func Diff(before, after []Content) (puts []Content, removes []string) {
	old := map[string][]byte{}
	for _, f := range before {
		old[f.Path] = f.Content
	}
	kept := map[string]bool{}
	for _, f := range after {
		kept[f.Path] = true
		if prev, ok := old[f.Path]; !ok || !bytes.Equal(prev, f.Content) {
			puts = append(puts, f)
		}
	}
	for _, f := range before {
		if !kept[f.Path] {
			removes = append(removes, f.Path)
		}
	}
	return puts, removes
}
