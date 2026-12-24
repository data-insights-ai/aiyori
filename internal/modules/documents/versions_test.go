// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

func (f team) saved() int {
	f.T.Helper()
	n, err := f.Service.SaveVersions(f.T.Context())
	if err != nil {
		f.T.Fatal(err)
	}
	return n
}

func (f team) versions(id uuid.UUID) []documents.Version {
	f.T.Helper()
	list, _, err := f.Service.Versions(f.ada, id, 0, 0)
	if err != nil {
		f.T.Fatal(err)
	}
	return list
}

// A version is kept once nobody wrote for a while, with everyone who did.
func TestAVersionIsKeptOnceEditsPause(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, documentstest.Typing(0, "world"))
	f.Send(f.ben, d.ID, documentstest.Typing(1, "hello "))
	if n := f.saved(); n != 0 {
		t.Errorf("%d kept while people write", n)
	}
	f.Now = f.Now.Add(3 * time.Minute)
	if n, again := f.saved(), f.saved(); n != 1 || again != 0 {
		t.Errorf("kept %d, then %d", n, again)
	}
	got := f.versions(d.ID)
	if len(got) != 1 || got[0].Version != 2 || len(got[0].Authors) != 2 {
		t.Errorf("versions: %+v", got)
	}
}

func TestAVersionIsKeptWhileMuchIsWritten(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	for v := range 200 {
		f.Send(f.ada, d.ID, documentstest.Typing(v, "x"))
	}
	if n := f.saved(); n != 1 {
		t.Errorf("%d kept after 200 commits", n)
	}
}

// Restoring is a commit of its own: what was there stays in the history,
// and what the document reads already is not kept or written again.
func TestAVersionIsRestored(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, documentstest.Typing(0, "first"))
	f.Now = f.Now.Add(time.Hour)
	f.saved()
	f.Send(f.ben, d.ID, documentstest.Typing(1, "not "))

	now, err := f.Service.Restore(f.ben, d.ID, 1)
	if err != nil || now.Version != 3 || now.UpdatedBy != f.benID {
		t.Fatalf("restored: %+v %v", now, err)
	}
	text, err := f.Service.Get(f.ada, d.ID)
	if err != nil || text.Tree.Markdown(nil) != "first" {
		t.Errorf("reads %q, %v", text.Tree.Markdown(nil), err)
	}
	if again, err := f.Service.Restore(f.ada, d.ID, 1); err != nil || again.Version != 3 {
		t.Errorf("restored again: %+v %v", again, err)
	}
	f.Now = f.Now.Add(time.Hour)
	f.saved()
	var kept []int
	for _, v := range f.versions(d.ID) {
		kept = append(kept, v.Version)
	}
	if !slices.Equal(kept, []int{3, 2, 1}) {
		t.Errorf("versions %v", kept)
	}
	before, err := f.Service.VersionOf(f.ada, d.ID, 2)
	if err != nil || before.Tree.Markdown(nil) != "not first" {
		t.Errorf("version 2 reads %q, %v", before.Tree.Markdown(nil), err)
	}
}

// Someone who writes meanwhile does not keep a version from coming back.
func TestAVersionIsRestoredBesideSomeoneWriting(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, documentstest.Typing(0, "first"))
	f.Now = f.Now.Add(time.Hour)
	f.saved()
	f.Send(f.ada, d.ID, documentstest.Typing(1, "not "))
	f.BeforeStoring = func() { f.Send(f.ben, d.ID, documentstest.Typing(2, "really ")) }
	if _, err := f.Service.Restore(f.ada, d.ID, 1); err != nil {
		t.Fatal(err)
	}
	text, err := f.Service.Get(f.ada, d.ID)
	if err != nil || text.Tree.Markdown(nil) != "first" {
		t.Errorf("reads %q, %v", text.Tree.Markdown(nil), err)
	}
	kept, _, err := f.Service.Versions(f.ada, d.ID, 0, 0)
	if err != nil || len(kept) != 2 {
		t.Fatalf("versions: %+v %v", kept, err)
	}
	replaced, err := f.Service.VersionOf(f.ada, d.ID, kept[0].Version)
	if err != nil || !strings.Contains(replaced.Tree.Markdown(nil), "really") {
		t.Errorf("the text the restore replaced is kept as %q, %v", replaced.Tree.Markdown(nil), err)
	}
}

func TestWhoMaySeeAndRestoreVersions(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, documentstest.Typing(0, "first"))
	f.Now = f.Now.Add(time.Hour)
	f.saved()
	outside := f.eve
	if _, _, err := f.Service.Versions(outside, d.ID, 0, 0); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("listed from outside: %v", err)
	}
	if _, err := f.Service.VersionOf(outside, d.ID, 1); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("read from outside: %v", err)
	}
	if _, err := f.Service.Restore(outside, d.ID, 1); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("restored from outside: %v", err)
	}
	if _, err := f.Service.Restore(f.ada, d.ID, 7); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("a version there is none of: %v", err)
	}
}

// A restore counts by what it stores, before it stores anything; one that
// changes nothing keeps nothing.
func TestALargeRestoreCountsByItsSize(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	for v := range 4 {
		f.Send(f.ada, d.ID, documentstest.Typing(v, strings.Repeat("x", 200<<10)))
	}
	f.Now = f.Now.Add(time.Hour)
	f.saved()
	f.Limiter.Left = 1
	if _, err := f.Service.Restore(f.ada, d.ID, 4); err != nil {
		t.Errorf("what it reads already: %v", err)
	}
	f.Limiter.Left = -1
	f.Send(f.ada, d.ID, documentstest.Typing(4, "more "))

	f.Limiter.Left = 40 // the text it keeps is 800 KiB, 50 commits' worth
	if _, err := f.Service.Restore(f.ada, d.ID, 4); !errors.Is(err, documents.ErrTooMany) {
		t.Errorf("past the rate: %v", err)
	}
	if got := f.versions(d.ID); len(got) != 1 {
		t.Errorf("a refused restore kept a version: %+v", got)
	}
	f.Limiter.Left = 200
	if _, err := f.Service.Restore(f.ada, d.ID, 4); err != nil {
		t.Errorf("within the rate: %v", err)
	}
}
