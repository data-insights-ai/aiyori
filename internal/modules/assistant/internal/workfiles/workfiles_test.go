// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles_test

import (
	"archive/tar"
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// No spelling of a path leaves the workspace: absolute paths, parent
// parts, backslashes, control characters and empty parts are refused; a
// leading "./" is dropped.
func TestAPathStaysInTheWorkspace(t *testing.T) {
	for _, bad := range []string{
		"", "/etc/passwd", "../x", "a/../../x", "a//b", "a/./b", `a\..\b`, "a\x00b", "a\nb", "\xff", "./", strings.Repeat("a/", 21) + "a",
	} {
		if _, err := workfiles.CleanPath(bad); !errors.Is(err, workfiles.ErrPath) {
			t.Errorf("%q: %v, want ErrPath", bad, err)
		}
	}
	if p, err := workfiles.CleanPath("././notes/plan.md"); err != nil || p != "notes/plan.md" {
		t.Errorf("got %q %v", p, err)
	}
	if d, err := workfiles.CleanDir("notes/"); err != nil || d != "notes" || !workfiles.Under("notes/plan.md", d) || workfiles.Under("notes2/x", d) {
		t.Errorf("dir %q %v", d, err)
	}
}

func bundle(t *testing.T, headers ...tar.Header) []byte {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, h := range headers {
		body := []byte(h.Linkname)
		if h.Typeflag == tar.TypeReg {
			h.Size, h.Linkname = int64(len(body)), ""
		}
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = w.Write(body)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A command's archive is untrusted: links, devices and paths out of the
// workspace are left out and counted; more than the workspace holds
// fails as a whole.
func TestABundleKeepsPlainFilesOnly(t *testing.T) {
	archive := bundle(t,
		tar.Header{Name: "./", Typeflag: tar.TypeDir},
		tar.Header{Name: "./a.txt", Typeflag: tar.TypeReg, Linkname: "A"},
		tar.Header{Name: "../up.txt", Typeflag: tar.TypeReg, Linkname: "x"},
		tar.Header{Name: "/abs.txt", Typeflag: tar.TypeReg, Linkname: "x"},
		tar.Header{Name: "./link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		tar.Header{Name: "./hard", Typeflag: tar.TypeLink, Linkname: "a.txt"},
		tar.Header{Name: "./dev", Typeflag: tar.TypeChar},
	)
	files, skipped, err := workfiles.ReadBundle(archive, 1<<20)
	if err != nil || skipped != 5 || len(files) != 1 || files[0].Path != "a.txt" || string(files[0].Content) != "A" {
		t.Fatalf("files %+v, skipped %d, %v", files, skipped, err)
	}
	_, _, err = workfiles.ReadBundle(bundle(t, tar.Header{Name: "big", Typeflag: tar.TypeReg, Linkname: "0123456789"}), 5)
	if !errors.Is(err, workfiles.ErrFull) {
		t.Errorf("over the bound: %v", err)
	}
}

func TestADiffNamesWhatChanged(t *testing.T) {
	before := []workfiles.Content{{Path: "same", Content: []byte("1")}, {Path: "changed", Content: []byte("1")}, {Path: "gone", Content: []byte("1")}}
	after := []workfiles.Content{{Path: "same", Content: []byte("1")}, {Path: "changed", Content: []byte("2")}, {Path: "new", Content: []byte("3")}}
	puts, removes := workfiles.Diff(before, after)
	var names []string
	for _, p := range puts {
		names = append(names, p.Path)
	}
	if !slices.Equal(names, []string{"changed", "new"}) || !slices.Equal(removes, []string{"gone"}) {
		t.Errorf("puts %v, removes %v", names, removes)
	}
}
