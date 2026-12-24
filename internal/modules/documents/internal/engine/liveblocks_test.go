// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
)

func live(params string) string {
	return `{"type":"liveBlock","attrs":{"kind":"tickets","params":` + params + `}}`
}

func onlyOpen(kind string, params map[string]any) error {
	if kind != "tickets" || params["state"] != "open" {
		return errors.New("no such tickets")
	}
	return nil
}

// A live block a commit adds is its module's to take; one the document has
// already stays, whatever its module says by now.
func TestALiveBlockIsItsModulesToTake(t *testing.T) {
	commit := func(doc Doc, node string, accept func(string, map[string]any) error) (Doc, error) {
		l := roomy
		l.LiveBlock = accept
		next, _, err := doc.Commit(t.Context(), nil, jsontext.Value(`[`+insert(0, node)+`]`), l)
		return next, err
	}
	doc, err := commit(Empty(), live(`{"state":"open"}`), onlyOpen)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := commit(doc, live(`{"state":"lost"}`), onlyOpen); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "no such tickets") {
		t.Errorf("other parameters: %v", err)
	}
	if _, err := commit(doc, live(`["open"]`), onlyOpen); !errors.Is(err, ErrRefused) {
		t.Errorf("a list as parameters: %v", err)
	}
	if _, err := commit(doc, live(`{"state":"open","more":"`+strings.Repeat("x", maxParams)+`"}`), onlyOpen); !errors.Is(err, ErrRefused) {
		t.Errorf("large parameters: %v", err)
	}
	if _, err := commit(doc, para("more"), nil); err != nil {
		t.Errorf("writing beside a block whose module is gone: %v", err)
	}
	if _, err := commit(Empty(), live(`{"state":"open"}`), nil); !errors.Is(err, ErrRefused) {
		t.Errorf("a new block of no module: %v", err)
	}
}

func TestALiveBlockIsALinkInMarkdown(t *testing.T) {
	doc := read(t, `{"type":"doc","content":[`+live(`{"state":"open","of":["a b","c"],"limit":5}`)+`,`+live(`{}`)+`]}`)
	names := func(string) string { return "listTickets" }
	want := "[listTickets](<aiyori:live/tickets?limit=5&of=a+b&of=c&state=open>)\n\n[listTickets](<aiyori:live/tickets>)"
	if got := doc.Markdown(names); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := doc.Markdown(nil); !strings.HasPrefix(got, "[live block](<") {
		t.Errorf("of an unknown kind: %s", got)
	}
}

// A commit adds no more live blocks than fit; one that is past the bound
// already is still written in.
func TestLiveBlocksAreBounded(t *testing.T) {
	any := func(string, map[string]any) error { return nil }
	commit := func(doc Doc, node string, all, tickets int) (Doc, error) {
		l := roomy
		l.LiveBlock, l.LiveBlocks, l.MostLive = any, all, func(string) int { return tickets }
		next, _, err := doc.Commit(t.Context(), nil, jsontext.Value(`[`+insert(0, node)+`]`), l)
		return next, err
	}
	doc := Empty()
	for range 2 {
		next, err := commit(doc, live(`{"state":"open"}`), 2, 2)
		if err != nil {
			t.Fatal(err)
		}
		doc = next
	}
	for name, c := range map[string][2]int{"of all kinds": {2, 5}, "of its kind": {5, 2}} {
		if _, err := commit(doc, live(`{"state":"open"}`), c[0], c[1]); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "at most 2") {
			t.Errorf("a third one the same, past the bound %s: %v", name, err)
		}
	}
	if _, err := commit(doc, para("more"), 1, 1); err != nil {
		t.Errorf("writing in a document past the bound: %v", err)
	}
}
