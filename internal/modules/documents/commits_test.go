// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"encoding/json/jsontext"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

// Two people who write at once both keep what they wrote: the later commit
// is moved over the earlier one, and both screens hear of it.
func TestTwoCommitsOfOneVersionBothCount(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	first := f.Send(f.ada, d.ID, documentstest.Typing(0, "world"))
	second := f.Send(f.ben, d.ID, documentstest.Typing(0, "hello "))
	if first.Version != 1 || second.Version != 2 || second.By != f.benID {
		t.Errorf("versions %d and %d", first.Version, second.Version)
	}
	got, err := f.Service.Get(f.ada, d.ID)
	if err != nil || got.Version != 2 || got.UpdatedBy != f.benID {
		t.Errorf("the document: %+v %v", got.Document, err)
	}
	if text := got.Tree.Markdown(nil); text != "worldhello " && text != "hello world" {
		t.Errorf("text %q lost something", text)
	}
	if e := f.Store.Events(); e[len(e)-1] != (documents.Event{ChannelID: f.channel, DocumentID: d.ID, Version: 2, Change: documents.TextMoved}) {
		t.Errorf("events: %+v", e)
	}
}

// A commit another one overtakes while it is worked out is worked out
// again on top of it.
func TestAnOvertakenCommitIsWorkedOutAgain(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.BeforeStoring = func() { f.Send(f.ben, d.ID, documentstest.Typing(0, "first ")) }
	c := f.Send(f.ada, d.ID, documentstest.Typing(0, "second"))
	if c.Version != 2 || c.By != f.adaID {
		t.Errorf("stored as %+v", c)
	}
	commits, more, err := f.Service.Commits(f.ada, d.ID, 0, 10)
	if err != nil || more || len(commits) != 2 || commits[0].By != f.benID {
		t.Errorf("commits: %+v %v %v", commits, more, err)
	}
}

// The same ref counts once, also after others; it is its sender's own.
func TestACommitSentTwiceCountsOnce(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	c := documentstest.Typing(0, "once")
	f.Send(f.ada, d.ID, c)
	f.Send(f.ben, d.ID, documentstest.Typing(1, "more "))
	again := f.Send(f.ada, d.ID, c)
	if again.Version != 1 {
		t.Errorf("sent again: version %d", again.Version)
	}
	if _, err := f.Service.Send(f.ben, d.ID, c); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("another's ref: %v", err)
	}
}

// Its first sending may end while the second is still worked out, even at
// the last try: the second is answered with it, not told it is behind,
// after which the client would send the steps as a new commit.
func TestACommitWhoseTwinGetsInAtTheLastTryIsThatOne(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	twin := documentstest.Typing(0, "once")
	var overtake func(n int) func()
	overtake = func(n int) func() {
		return func() {
			if n == 1 {
				f.Send(f.ada, d.ID, twin)
				return
			}
			f.Send(f.ben, d.ID, documentstest.Typing(0, "x"))
			f.BeforeStoring = overtake(n - 1)
		}
	}
	const tries = 5
	f.BeforeStoring = overtake(tries)
	c := f.Send(f.ada, d.ID, twin)
	if c.Version != tries || c.Ref != twin.Ref {
		t.Errorf("answered with %+v", c)
	}
	got, err := f.Service.Get(f.ada, d.ID)
	if err != nil || got.Version != tries {
		t.Errorf("the document: %+v %v", got.Document, err)
	}
}

func TestWhatACommitIsRefusedFor(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	for range 3 {
		f.Send(f.ada, d.ID, documentstest.Typing(0, "x"))
	}
	f.Store.Forget(d.ID, 1)
	changed := func(change func(*documents.NewCommit)) documents.NewCommit {
		c := documentstest.Typing(3, "x")
		change(&c)
		return c
	}
	for name, c := range map[string]struct {
		in   documents.NewCommit
		want error
	}{
		"an older schema": {changed(func(c *documents.NewCommit) { c.Schema-- }), documents.ErrOutdated},
		"a later schema":  {changed(func(c *documents.NewCommit) { c.Schema++ }), documents.ErrNewer},
		"no ref":          {changed(func(c *documents.NewCommit) { c.Ref = uuid.UUID{} }), documents.ErrInvalidInput},
		"a version to be": {changed(func(c *documents.NewCommit) { c.Version = 4 }), documents.ErrInvalidInput},
		"steps no editor makes": {changed(func(c *documents.NewCommit) {
			c.Steps = jsontext.Value(`[{"stepType":"replace","from":900,"to":900}]`)
		}), documents.ErrInvalidInput},
		"commits kept no longer": {documentstest.Typing(0, "x"), documents.ErrBehind},
	} {
		_, err := f.Service.Send(f.ada, d.ID, c.in)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if _, _, err := f.Service.Commits(f.ada, d.ID, 0, 10); !errors.Is(err, documents.ErrBehind) {
		t.Errorf("commits kept no longer: %v", err)
	}
	commits, more, err := f.Service.Commits(f.ada, d.ID, 1, 1)
	if err != nil || !more || len(commits) != 1 || commits[0].Version != 2 {
		t.Errorf("a page of commits: %+v %v %v", commits, more, err)
	}
	f.Limiter.Left = 0
	if _, err := f.Service.Send(f.ada, d.ID, documentstest.Typing(3, "x")); !errors.Is(err, documents.ErrTooMany) {
		t.Errorf("past the rate: %v", err)
	}
	got, err := f.Service.Get(f.ada, d.ID)
	if err != nil || got.Version != 3 {
		t.Errorf("the document after refusals: %+v %v", got.Document, err)
	}
}
