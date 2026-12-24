// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

func commit(version int, steps string) documents.NewCommit {
	return documents.NewCommit{Version: version, Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Steps: jsontext.Value(steps)}
}

// comments are the document's, as ada reads them.
func (f team) comments(id uuid.UUID) []documents.CommentView {
	f.T.Helper()
	d, err := f.Service.Get(f.ada, id)
	if err != nil {
		f.T.Fatal(err)
	}
	version, list, err := f.Service.Comments(f.ada, id)
	if err != nil || version != d.Version {
		f.T.Fatalf("comments at version %d of %d: %v", version, d.Version, err)
	}
	return list
}

// commented is a document that reads "Hello world" with ben's comment on
// "world".
func (f team) commented() (documents.Text, documents.CommentView) {
	f.T.Helper()
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, documentstest.Typing(0, "Hello world"))
	c, err := f.Service.Comment(f.ben, d.ID, documents.NewComment{Markdown: "which one?", Version: 1, Range: documents.Range{From: 7, To: 12}})
	if err != nil {
		f.T.Fatal(err)
	}
	return d, c
}

// A comment is a message: an API key that may only write documents makes
// none.
func TestACommentNeedsTheScopeToWriteMessages(t *testing.T) {
	f := newTeam(t)
	d, _ := f.commented()
	ben, err := identity.PrincipalFrom(f.ben)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		scopes []string
		want   error
	}{
		"documents alone":        {[]string{identity.ScopeChannelDocumentsWrite}, identity.ErrForbidden},
		"documents and messages": {[]string{identity.ScopeChannelDocumentsWrite, identity.ScopeChatWrite}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			keyed := ben
			keyed.KeyID, keyed.Scopes = uuid.NewV7(), tc.scopes
			before := len(f.comments(d.ID))
			_, err := f.Service.Comment(identity.WithPrincipal(t.Context(), keyed), d.ID,
				documents.NewComment{Markdown: "and this?", Version: 1, Range: documents.Range{From: 1, To: 6}})
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			added := len(f.comments(d.ID)) - before
			if (added == 1) != (tc.want == nil) {
				t.Fatalf("%d comments added", added)
			}
		})
	}
}

// A long quote ends before a mention it would cut in two.
func TestAQuoteEndsBeforeHalfAMention(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, mentioning(0, f.benID.String()))
	f.Send(f.ada, d.ID, documentstest.Typing(1, strings.Repeat("a", 190)))
	c, err := f.Service.Comment(f.ada, d.ID, documents.NewComment{Markdown: "long", Version: 2, Range: documents.Range{From: 1, To: 192}})
	if want := strings.Repeat("a", 190) + "…"; err != nil || c.Words != want {
		t.Errorf("quotes %q, %v", c.Words, err)
	}
}

// A comment is a reply in the document's thread and stays on its words
// through every edit around and in them.
func TestACommentStaysOnItsWords(t *testing.T) {
	for name, tc := range map[string]struct {
		steps string
		words string
		at    documents.Range
	}{
		"typing before": {`[{"stepType":"replace","from":1,"to":1,"slice":{"content":[{"type":"text","text":"Oh, "}]}}]`, "world", documents.Range{From: 11, To: 16}},
		"typing at its edges": {`[{"stepType":"replace","from":12,"to":12,"slice":{"content":[{"type":"text","text":"!"}]}},
			{"stepType":"replace","from":7,"to":7,"slice":{"content":[{"type":"text","text":"my "}]}}]`, "world", documents.Range{From: 10, To: 15}},
		"typing inside": {`[{"stepType":"replace","from":9,"to":9,"slice":{"content":[{"type":"text","text":"-"}]}}]`, "wo-rld", documents.Range{From: 7, To: 13}},
		"a new line before": {`[{"stepType":"replace","from":7,"to":7,"slice":{"content":[{"type":"paragraph"},{"type":"paragraph"}],
			"openStart":1,"openEnd":1},"structure":true}]`, "world", documents.Range{From: 9, To: 14}},
		"a heading": {`[{"stepType":"replaceAround","from":0,"to":13,"gapFrom":1,"gapTo":12,"insert":1,
			"slice":{"content":[{"type":"heading","attrs":{"level":2}}]},"structure":true}]`, "world", documents.Range{From: 7, To: 12}},
		"a list": {`[{"stepType":"replaceAround","from":0,"to":13,"gapFrom":0,"gapTo":13,"insert":2,
			"slice":{"content":[{"type":"bulletList","content":[{"type":"listItem"}]}]},"structure":true}]`, "world", documents.Range{From: 9, To: 14}},
		"a join": {`[{"stepType":"replace","from":0,"to":0,"slice":{"content":[{"type":"paragraph","content":[{"type":"text","text":"So "}]}]}},
			{"stepType":"replace","from":4,"to":6,"structure":true}]`, "world", documents.Range{From: 10, To: 15}},
		"half its deletion": {`[{"stepType":"replace","from":5,"to":9}]`, "rld", documents.Range{From: 5, To: 8}},
		"its deletion":      {`[{"stepType":"replace","from":5,"to":12}]`, "", documents.Range{From: 5, To: 5}},
		"text where it was deleted": {`[{"stepType":"replace","from":7,"to":12},
			{"stepType":"replace","from":7,"to":7,"slice":{"content":[{"type":"text","text":"earth"}]}}]`, "", documents.Range{From: 12, To: 12}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTeam(t)
			d, c := f.commented()
			f.Send(f.ada, d.ID, commit(1, tc.steps))
			check := func(when string) {
				t.Helper()
				got := f.comments(d.ID)
				if len(got) != 1 || got[0].MessageID != c.MessageID || got[0].Words != tc.words || got[0].Range != tc.at || got[0].By != f.benID {
					t.Errorf("%s: %+v", when, got)
				}
			}
			check("before a version is kept")
			f.paused() // stores where it stands, so no read goes through all commits
			f.Stored(d.ID, 2)
			check("after")
		})
	}
}

func TestACommentIsAReplyInTheThread(t *testing.T) {
	f := newTeam(t)
	d, c := f.commented()
	m, err := f.Stack.Service.Message(f.ada, c.MessageID)
	if err != nil || m.ThreadRootID != d.MessageID || m.Markdown != "which one?" || m.AuthorID != f.benID || c.Words != "world" {
		t.Errorf("the reply: %+v %v", m, err)
	}
	if err := f.Messages.Delete(f.ben, c.MessageID); err != nil {
		t.Fatal(err)
	}
	if got := f.comments(d.ID); len(got) != 0 {
		t.Errorf("a deleted comment is listed: %+v", got)
	}
}

// Restoring a version keeps the comments on what it does not change.
func TestACommentOutlastsARestore(t *testing.T) {
	f := newTeam(t)
	d, _ := f.commented()
	f.paused()
	f.Send(f.ada, d.ID, documentstest.Typing(1, "Oh, "))
	if _, err := f.Service.Restore(f.ada, d.ID, 1); err != nil {
		t.Fatal(err)
	}
	if got := f.comments(d.ID); len(got) != 1 || got[0].Words != "world" {
		t.Errorf("after a restore: %+v", got)
	}
}

// A range is the caller's, at the version they see.
func TestWhatMayBeCommented(t *testing.T) {
	f := newTeam(t)
	d, _ := f.commented()
	f.Send(f.ada, d.ID, documentstest.Typing(1, "Oh, "))
	late, err := f.Service.Comment(f.ada, d.ID, documents.NewComment{Markdown: "hi", Version: 1, Range: documents.Range{From: 1, To: 6}})
	if err != nil || late.Words != "Hello" || late.Version != 2 {
		t.Errorf("on an older version: %+v %v", late, err)
	}
	for name, tc := range map[string]struct {
		in   documents.NewComment
		want error
	}{
		"nothing":       {documents.NewComment{Markdown: "x", Version: 2, Range: documents.Range{From: 3, To: 3}}, documents.ErrInvalidInput},
		"backwards":     {documents.NewComment{Markdown: "x", Version: 2, Range: documents.Range{From: 5, To: 3}}, documents.ErrInvalidInput},
		"past the end":  {documents.NewComment{Markdown: "x", Version: 2, Range: documents.Range{From: 3, To: 300}}, documents.ErrInvalidInput},
		"no words":      {documents.NewComment{Markdown: "x", Version: 2, Range: documents.Range{From: 0, To: 1}}, documents.ErrInvalidInput},
		"a later state": {documents.NewComment{Markdown: "x", Version: 9, Range: documents.Range{From: 1, To: 3}}, documents.ErrInvalidInput},
	} {
		if _, err := f.Service.Comment(f.ada, d.ID, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	in := documents.NewComment{Markdown: "x", Version: 2, Range: documents.Range{From: 1, To: 3}}
	if _, err := f.Service.Comment(f.eve, d.ID, in); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("from outside: %v", err)
	}
	if _, _, err := f.Service.Comments(f.eve, d.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("read from outside: %v", err)
	}
}

func TestADocumentHasSoManyComments(t *testing.T) {
	f := newTeam(t)
	d, first := f.commented()
	err := f.Store.InTx(t.Context(), func(ctx context.Context, tx documents.Store) error {
		for range documents.MaxComments - 1 {
			c := first.Comment
			c.MessageID = f.Post(f.ada, f.channel, "one more").ID
			if err := tx.InsertComment(ctx, c); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	in := documents.NewComment{Markdown: "x", Version: 1, Range: documents.Range{From: 1, To: 3}}
	if _, err := f.Service.Comment(f.ada, d.ID, in); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("past the most: %v", err)
	}
	if err := f.Messages.Delete(f.ben, first.MessageID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Comment(f.ada, d.ID, in); err != nil {
		t.Errorf("after one was deleted: %v", err)
	}
}
