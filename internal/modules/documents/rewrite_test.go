// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// A document gets another title and text in the place of all its blocks,
// and is as its writer left it afterwards; written back it is as before.
func TestADocumentIsRewritten(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Guide")
	texts := []string{"# First\n\nRead this.\n\n- one\n- two", "Only this."}
	at := d.UpdatedAt
	for _, i := range []int{0, 1, 0} {
		f.Now = f.Now.Add(time.Minute)
		title := []string{"Guide", "Handbook"}[i]
		got, err := f.Service.Rewrite(f.ada, d.ID, at, title, texts[i])
		if err != nil {
			t.Fatal(err)
		}
		at = got.UpdatedAt
		since, err := f.Service.SinceWritten(f.ada, d.ID, at)
		if err != nil || !since.Untouched || since.Title != title || strings.TrimSpace(since.Markdown) != texts[i] || !since.UpdatedAt.Equal(at) {
			t.Fatalf("text %d: %+v %v", i, since, err)
		}
	}
	if _, err := f.Service.Rewrite(f.ada, d.ID, d.UpdatedAt, "Late", "Late."); !errors.Is(err, documents.ErrChanged) {
		t.Errorf("on what was read before: %v", err)
	}
}

// A document someone changed or replied to since is not as it was written,
// and who may not edit it is refused before anything is written.
func TestSinceWrittenTellsWhoTouchedADocument(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Guide")
	if _, err := f.Messages.Post(f.ben, f.channel, chat.NewMessage{Markdown: "Why?", ThreadRootID: d.MessageID}); err != nil {
		t.Fatal(err)
	}
	since, err := f.Service.SinceWritten(f.ada, d.ID, d.UpdatedAt)
	if err != nil || since.Untouched {
		t.Errorf("replied to: %+v %v", since, err)
	}
	if _, err := f.Service.SinceWritten(f.eve, d.ID, d.UpdatedAt); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("outside: %v", err)
	}
	if err := f.Service.CheckRewrite(f.eve, d.ID, "Guide", "Text."); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("rewriting outside: %v", err)
	}
	if err := f.Service.CheckRewrite(f.ada, d.ID, strings.Repeat("x", 1000), "Text."); !errors.Is(err, documents.ErrInvalidInput) {
		t.Errorf("a title too long: %v", err)
	}
	if err := f.Service.CheckRewrite(f.ben, d.ID, "Guide", "Text."); err != nil {
		t.Errorf("a member: %v", err)
	}
}

// A text that is refused once the title was changed puts the title back
// and says when that was, so that the document still counts as untouched.
func TestARefusedRewriteSaysWhenItPutTheTitleBack(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Guide")
	f.Now = f.Now.Add(time.Minute)
	got, err := f.Service.Rewrite(f.ada, d.ID, d.UpdatedAt, "Handbook", strings.Repeat("Far too long. ", 1<<20))
	if err == nil || got.Title != "Guide" || !got.UpdatedAt.After(d.UpdatedAt) {
		t.Fatalf("rewritten: %q at %v, %v", got.Title, got.UpdatedAt, err)
	}
	since, err := f.Service.SinceWritten(f.ada, d.ID, got.UpdatedAt)
	if err != nil || !since.Untouched || since.Title != "Guide" {
		t.Errorf("since: %+v %v", since, err)
	}
}
