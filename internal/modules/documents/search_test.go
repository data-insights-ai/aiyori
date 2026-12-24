// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"log/slog"
	"slices"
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

// replaces puts blocks of these texts from from to to stood.
func (f team) replaces(id uuid.UUID, version, from, to int, texts ...string) {
	f.T.Helper()
	blocks := make([]string, len(texts))
	for i, text := range texts {
		blocks[i] = `{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}`
	}
	f.Send(f.ada, id, documents.NewCommit{Version: version, Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Steps: jsontext.Value(
		fmt.Sprintf(`[{"stepType":"replace","from":%d,"to":%d,"slice":{"content":[%s]}}]`, from, to, strings.Join(blocks, ",")),
	)})
}

func plain(snippet []search.SnippetPart) string {
	var b strings.Builder
	for _, p := range snippet {
		b.WriteString(p.Text)
	}
	return b.String()
}

// While people write in a document its index is behind. It is found all the
// same, by what still stands in it, whatever its size.
func TestADocumentPeopleWriteInIsFound(t *testing.T) {
	for name, filler := range map[string]string{"small": "Agenda", "large": strings.Repeat("agenda ", 20_000)} {
		t.Run(name, func(t *testing.T) {
			f := newTeam(t)
			d := f.Document(f.ada, f.channel, "Offsite")
			f.replaces(d.ID, 0, 0, 2, "The zeppelin leaves", "Bring a coat", filler)
			f.index()
			finds := func(q string, block int, text string) {
				t.Helper()
				got := f.finds(f.ada, q)
				if len(got) != 1 || got[0].ID != d.ID || got[0].Block == nil || *got[0].Block != block || !strings.Contains(plain(got[0].Snippet), text) {
					t.Errorf("%s: %+v, want block %d with %q", q, got, block, text)
				}
			}
			f.Now = f.Now.Add(time.Minute)
			f.replaces(d.ID, 1, 0, 0, "Hello")
			finds("zeppelin leaves", 1, "The zeppelin leaves")
			f.replaces(d.ID, 2, 7, 28, "The zeppelin leaves early")
			f.replaces(d.ID, 3, 0, 7)
			finds("zeppelin", 0, "leaves early")
			f.replaces(d.ID, 4, 0, 27, "Nothing")
			if got := f.finds(f.ada, "zeppelin"); len(got) != 0 {
				t.Errorf("deleted words are found: %+v", got)
			}
			if got := f.finds(f.ada, "offsite"); len(got) != 1 || got[0].Block != nil {
				t.Errorf("by the title: %+v", got)
			}
			if _, err := f.Service.Rename(f.ada, d.ID, "Party"); err != nil {
				t.Fatal(err)
			}
			if got := f.finds(f.ada, "offsite"); len(got) != 0 {
				t.Errorf("by an earlier title: %+v", got)
			}
		})
	}
}

// A title that has one of the words does not stand for a block that had
// another and is gone.
func TestALargeDocumentIsNotFoundByABlockThatIsGone(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Offsite")
	f.replaces(d.ID, 0, 0, 2, "Bring secretword", strings.Repeat("agenda ", 20_000))
	f.index()
	f.Now = f.Now.Add(time.Minute)
	f.replaces(d.ID, 1, 0, 18, "Gone")
	if got := f.finds(f.ada, "offsite secretword"); len(got) != 0 {
		t.Errorf("found %+v", got)
	}
	if got := f.finds(f.ada, "offsite"); len(got) != 1 || plain(got[0].Snippet) != "Gone" {
		t.Errorf("by the title: %+v", got)
	}
}

// broken keeps a document whose tree is tree.
func (f team) broken(title, tree string) documents.Document {
	f.T.Helper()
	posted := f.Document(f.ada, f.channel, title)
	d := documents.Document{
		ID: uuid.NewV7(), ChannelID: f.channel, MessageID: posted.MessageID, Title: title, CreatedAt: f.Now, UpdatedAt: f.Now,
	}
	err := f.Store.InTx(f.T.Context(), func(ctx context.Context, tx documents.Store) error {
		if err := tx.Delete(ctx, posted.ID); err != nil {
			return err
		}
		return tx.Insert(ctx, d, documents.State{Schema: documents.SchemaVersion, Tree: []byte(tree)}, 1000)
	})
	if err != nil {
		f.T.Fatal(err)
	}
	return d
}

func TestATextWithANULFromBeforeIsIndexed(t *testing.T) {
	f := newTeam(t)
	f.broken("Plan", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"zeppelin\u0000leaves"}]}]}`)
	f.index()
	if got := f.finds(f.ada, "leaves"); len(got) != 1 {
		t.Errorf("found %+v", got)
	}
}

// Documents that fail in every round leave room for the others.
func TestDocumentsThatFailDoNotStopTheIndex(t *testing.T) {
	f := newTeam(t)
	fine := f.Document(f.ada, f.channel, "Zeppelin")
	for range 100 {
		f.Now = f.Now.Add(time.Second)
		f.broken("Broken", `{"type":"nothing"}`)
	}
	for range 2 {
		if _, err := f.Service.IndexTexts(t.Context()); err == nil {
			t.Error("a document that fails is not reported")
		}
	}
	if got := f.finds(f.ada, "zeppelin"); len(got) != 1 || got[0].ID != fine.ID {
		t.Errorf("found %+v", got)
	}
}

func TestADocumentThatCannotBeReadIsLeftOutAlone(t *testing.T) {
	var logged bytes.Buffer
	f := newTeam(t, documents.WithLogger(slog.New(slog.NewTextHandler(&logged, nil))))
	fine, small := f.Document(f.ada, f.channel, "Zeppelin"), f.Document(f.ada, f.channel, "Zeppelin")
	f.index()
	broken := f.broken("Zeppelin", `{"type":"nothing"}`)
	x := documents.Index{Words: map[string]int{"zeppelin": 1}, Pieces: []documents.Piece{{Place: documents.TitlePlace, Text: "Zeppelin", Folded: " zeppelin "}}}
	if err := f.Store.SetIndex(t.Context(), broken, x); err != nil {
		t.Fatal(err)
	}
	f.Now = f.Now.Add(time.Minute)
	for _, id := range []uuid.UUID{broken.ID, small.ID} {
		if _, err := f.Service.Rename(f.ada, id, "Zeppelin too"); err != nil {
			t.Fatal(err)
		}
	}
	got := f.finds(f.ada, "zeppelin")
	if len(got) != 2 || !slices.ContainsFunc(got, func(h search.TextResult) bool { return h.ID == fine.ID }) {
		t.Errorf("found %+v", got)
	}
	if !strings.Contains(logged.String(), broken.ID.String()) {
		t.Errorf("logged %q", logged.String())
	}
}
