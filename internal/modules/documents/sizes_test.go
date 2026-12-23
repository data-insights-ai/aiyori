// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

// Large commits are read a few at a time, whatever the limit asked for, and
// none is moved over more than that: the whole of them would not fit into
// the api's memory.
func TestCommitsAreBoundedByTheirSize(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	const n, size = 12, 200 << 10
	for v := range n {
		// Each replaces the text before it, so the document stays small.
		f.Send(f.ada, d.ID, replacing(v, size))
	}
	read, pages := 0, 0
	for more := true; more; pages++ {
		var list []documents.Commit
		var err error
		list, more, err = f.Service.Commits(f.ada, d.ID, read, 200)
		if err != nil || len(list) == 0 || list[0].Version != read+1 {
			t.Fatalf("after %d: %d commits, %v", read, len(list), err)
		}
		read += len(list)
	}
	if read != n || pages != 2 {
		t.Errorf("%d commits on %d pages, want %d on 2", read, pages, n)
	}
	if _, err := f.Service.Send(f.ben, d.ID, documentstest.Typing(0, "x")); !errors.Is(err, documents.ErrBehind) {
		t.Errorf("a commit behind all of them: %v", err)
	}
	f.Send(f.ben, d.ID, documentstest.Typing(n-2, "x"))
}

func replacing(version, size int) documents.NewCommit {
	c := documentstest.Typing(version, strings.Repeat("a", size))
	if version > 0 {
		c.Steps = []byte(strings.Replace(string(c.Steps), `"to":1`, `"to":`+strconv.Itoa(size+1), 1))
	}
	return c
}

// A large commit counts as several, so nobody fills the database with a
// minute's worth of them.
func TestALargeCommitCountsAsSeveral(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Limiter.Left = 1000
	f.Send(f.ada, d.ID, documentstest.Typing(0, strings.Repeat("a", 160<<10)))
	if spent := 1000 - f.Limiter.Left; spent < 11 {
		t.Errorf("160 KiB counted as %d commits", spent)
	}
}

// A person's export goes through all their commits, page by page.
func TestTheExportHasEveryCommit(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	for v := range 20 {
		f.Send(f.ada, d.ID, documentstest.Typing(v, "x"))
	}
	f.Send(f.ben, d.ID, documentstest.Typing(20, "y"))
	seen := map[uuid.UUID]bool{}
	for c, err := range f.Service.CommitsBy(t.Context(), f.adaID) {
		if err != nil || c.By != f.adaID {
			t.Fatalf("%+v %v", c, err)
		}
		seen[c.Ref] = true
	}
	if len(seen) != 20 {
		t.Errorf("%d commits, want 20", len(seen))
	}
}
