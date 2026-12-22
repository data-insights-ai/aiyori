// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package extract_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive/extract"
)

// childEnv makes the test binary the role, as the api runs aiyori
// extract-text.
const childEnv = "EXTRACT_TEST_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) == "1" {
		if err := extract.Child(context.Background(), os.Args, os.Stdin, os.Stdout, 1<<20); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// build is a PDF of the objects, the first the catalog.
func build(objs ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

// runner reads in a child process that is stopped after limit.
func runner(t *testing.T, limit time.Duration) *extract.Runner {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The child runs with no environment but the one that makes it the role.
	return extract.NewRunner([]string{"/usr/bin/env", childEnv + "=1", exe}, limit)
}

// A PDF's text is read in a process of its own: a page tree that holds
// itself ends at the time limit as unreadable, a file that is no PDF too,
// and a count of two billion pages stops at MaxPages with no text. Only
// the cycle needs the short limit; the others get one no busy machine
// reaches, since the count case takes about as long as a second and
// either outcome of that race would be right.
func TestAPDFIsReadInItsOwnBoundedProcess(t *testing.T) {
	t.Parallel()
	r := runner(t, time.Minute)
	page := "<< /Type /Page /Parent 2 0 R /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>"
	stream := "BT /F1 12 Tf (Offer for ACME) Tj ET"
	good := build("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", page,
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream), "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	text, cut, err := r.Text(t.Context(), good, extract.PDF, 1000)
	if err != nil || cut || !bytes.Contains([]byte(text), []byte("Offer for ACME")) {
		t.Errorf("%q %v", text, err)
	}
	cycle := build("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [2 0 R] /Count 5 >>")
	text, _, err = runner(t, time.Second).Text(t.Context(), cycle, extract.PDF, 1000)
	if err == nil {
		t.Errorf("cycle: %q, want it unreadable", text)
	}
	text, _, err = r.Text(t.Context(), []byte("no pdf"), extract.PDF, 1000)
	if err == nil {
		t.Errorf("no pdf: %q, want it unreadable", text)
	}
	count := build("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [] /Count 2000000000 >>")
	text, cut, err = r.Text(t.Context(), count, extract.PDF, 1000)
	if err != nil || text != "" || !cut {
		t.Errorf("count: %q %v %v, want no text and its pages unread", text, cut, err)
	}
	_, _, err = (*extract.Runner)(nil).Text(t.Context(), good, extract.PDF, 1000)
	if !errors.Is(err, extract.ErrUnreadable) {
		t.Errorf("no role: %v", err)
	}
}

// An Office file is read in the same process, and a kind the role does
// not know is refused before it starts.
func TestAnOfficeFileIsReadInItsOwnProcessToo(t *testing.T) {
	t.Parallel()
	r := runner(t, time.Minute)
	doc := docx(t, "<d><p><t>Offer for ACME</t></p></d>")
	text, cut, err := r.Text(t.Context(), doc, extract.DOCX, 1000)
	if err != nil || cut || text != "Offer for ACME\n" {
		t.Errorf("%q %v %v", text, cut, err)
	}
	text, cut, err = r.Text(t.Context(), doc, extract.DOCX, 5)
	if err != nil || !cut || text != "Offer" {
		t.Errorf("in five bytes: %q %v %v", text, cut, err)
	}
	large := append(docx(t, "<d/>"), make([]byte, extract.MaxFile)...)
	if _, _, err := r.Text(t.Context(), large, extract.DOCX, 1000); !errors.Is(err, extract.ErrUnreadable) {
		t.Errorf("a file past the bound: %v", err)
	}
	if _, _, err := r.Text(t.Context(), doc, "exe", 1000); !errors.Is(err, extract.ErrUnreadable) {
		t.Errorf("an unknown kind: %v", err)
	}
}

// docx is a Word file of a document part.
func docx(t *testing.T, document string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("word/document.xml")
	_, _ = w.Write([]byte(document))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
