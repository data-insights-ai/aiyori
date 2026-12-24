// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"context"
	"encoding/json/jsontext"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

// searched is chat's search over the documents of f.
func (f team) searched() *search.Service {
	s := search.New(f.Stack.Service, f.Stack.Store)
	s.SetTexts(func() []search.Texts { return []search.Texts{f.Service} })
	return s
}

func (f team) index() {
	f.T.Helper()
	if _, err := f.Service.IndexTexts(f.T.Context()); err != nil {
		f.T.Fatal(err)
	}
}

func (f team) finds(ctx context.Context, q string) []search.TextResult {
	f.T.Helper()
	page, err := f.searched().Search(ctx, q, search.Relevance, "", 0)
	if err != nil {
		f.T.Fatal(err)
	}
	return page.Texts
}

// steps replace the document's first paragraph by three blocks.
func (f team) written(id uuid.UUID) {
	f.T.Helper()
	f.Send(f.ada, id, documents.NewCommit{Version: 0, Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Steps: jsontext.Value(
		`[{"stepType":"replace","from":0,"to":2,"slice":{"content":[` +
			`{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Goals"}]},` +
			`{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"Ship the Überblick on Friday"}]}]}]},` +
			`{"type":"paragraph","content":[{"type":"text","text":"Friday is a holiday"}]}]}}]`)})
}

func TestTheSearchFindsTheBlockWithMostOfTheWords(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Launch plan")
	f.written(d.ID)
	f.index()
	for _, c := range []struct {
		q     string
		block int
	}{
		{"goals", 0}, {"friday", 1}, {"uberblick friday", 1}, {"friday holiday", 2}, {`"is a holiday"`, 2}, {"launch holiday", 2}, {"launch", -1},
	} {
		got := f.finds(f.ada, c.q)
		if len(got) != 1 || got[0].ID != d.ID || got[0].Title != "Launch plan" || got[0].MessageID != d.MessageID {
			t.Errorf("%s: %+v", c.q, got)
			continue
		}
		if b := got[0].Block; (b == nil) != (c.block < 0) || b != nil && *b != c.block {
			t.Errorf("%s: block %v, want %d", c.q, b, c.block)
		}
	}
	for _, q := range []string{"missing", "friday missing", `"holiday is"`} {
		if got := f.finds(f.ada, q); len(got) != 0 {
			t.Errorf("%s: %+v", q, got)
		}
	}
}

// Words deleted since the index was written are not found, new ones once
// it is written again.
func TestTheSearchReadsTheDocumentAsItIsNow(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, documentstest.Typing(0, "secret"))
	f.index()
	if got := f.finds(f.ada, "secret"); len(got) != 1 {
		t.Fatalf("found %+v", got)
	}
	f.Send(f.ada, d.ID, documents.NewCommit{
		Version: 1, Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Steps: jsontext.Value(`[{"stepType":"replace","from":1,"to":7}]`),
	})
	f.Now = f.Now.Add(1)
	if got := f.finds(f.ada, "secret"); len(got) != 0 {
		t.Errorf("deleted words are found: %+v", got)
	}
	if _, err := f.Service.Rename(f.ada, d.ID, "Budget"); err != nil {
		t.Fatal(err)
	}
	f.index()
	if got := f.finds(f.ada, "budget"); len(got) != 1 {
		t.Errorf("the new title: %+v", got)
	}
	if err := f.Service.Delete(f.ada, d.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.finds(f.ada, "budget"); len(got) != 0 {
		t.Errorf("a deleted document is found: %+v", got)
	}
}

func TestWhoDoesNotReadTheConversationFindsNoDocumentOfIt(t *testing.T) {
	f := newTeam(t)
	private := f.Channel(f.ada, "private", chat.KindPrivate).ID
	f.Document(f.ada, private, "Merger")
	f.index()
	if got := f.finds(f.ada, "merger"); len(got) != 1 {
		t.Errorf("a member finds %+v", got)
	}
	if got := f.finds(f.eve, "merger"); len(got) != 0 {
		t.Errorf("someone else finds %+v", got)
	}
}

// The best document is found however many newer ones have one of the words.
func TestAQuestionFindsTheBestDocumentBehindManyNewerOnes(t *testing.T) {
	f := newTeam(t)
	best := f.Document(f.ada, f.channel, "Zeppelin")
	f.Send(f.ada, best.ID, documentstest.Typing(0, "when does it leave"))
	for range 25 {
		f.Now = f.Now.Add(time.Minute)
		f.Document(f.ada, f.channel, "It does")
	}
	f.index()
	page, err := f.searched().SearchWorkspace(f.ada, search.WorkspaceQuery{Q: "when does the zeppelin leave"})
	if err != nil || len(page.Texts) == 0 || page.Texts[0].ID != best.ID {
		t.Errorf("found %+v, %v; want %s first", page.Texts, err, best.ID)
	}
}

// A document people write in right now is found by its text as it is, but a
// large one, which costs too much to read, only once the round wrote it.
func TestADocumentTheIndexIsBehindOfIsReadWhenSmall(t *testing.T) {
	f := newTeam(t)
	small, large := f.Document(f.ada, f.channel, "Zeppelin"), f.Document(f.ada, f.channel, "Zeppelin")
	f.index()
	f.Now = f.Now.Add(time.Minute)
	f.Send(f.ada, small.ID, documentstest.Typing(0, "leaves"))
	f.Send(f.ada, large.ID, documentstest.Typing(0, strings.Repeat("leaves ", 20_000)))
	if got := f.finds(f.ada, "zeppelin leaves"); len(got) != 1 || got[0].ID != small.ID || *got[0].Block != 0 {
		t.Errorf("before the round: %d hits", len(got))
	}
	f.index()
	if got := f.finds(f.ada, "zeppelin leaves"); len(got) != 2 {
		t.Errorf("after it: %d hits", len(got))
	}
}
