// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"testing"
)

var wide = Limits{Bytes: 1 << 20, Blocks: 2000}

// swapped makes swaps on d as a commit and answers what the server stores.
func swapped(t *testing.T, d Doc, swaps []Swap) (Doc, jsontext.Value, []Swap) {
	t.Helper()
	steps, made, err := d.Swapped(swaps)
	if err != nil {
		t.Fatalf("swap: %v", err)
	}
	next, applied, err := d.Commit(t.Context(), nil, steps, wide)
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	return next, applied, made
}

func planned(t *testing.T, d Doc, edits ...Edit) []Swap {
	t.Helper()
	swaps, err := d.Plan(edits)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	return swaps
}

func TestEditsByBlocks(t *testing.T) {
	const text = "# Plan\n\none\n\ntwo\n\nthree"
	names := fromText(t, text).Outline(nil)
	for name, tc := range map[string]struct {
		edits []Edit
		want  string
	}{
		"replace":          {[]Edit{{Replace, names[1].Name, fromText(t, "uno\n\ndue")}}, "# Plan\n\nuno\n\ndue\n\ntwo\n\nthree"},
		"delete":           {[]Edit{{Replace, names[2].Name, Doc{}}}, "# Plan\n\none\n\nthree"},
		"insert":           {[]Edit{{InsertAfter, names[0].Name, fromText(t, "intro")}, {InsertAfter, names[0].Name, fromText(t, "more")}}, "# Plan\n\nintro\n\nmore\n\none\n\ntwo\n\nthree"},
		"at the start":     {[]Edit{{InsertAfter, "", fromText(t, "note")}}, "note\n\n" + text},
		"append":           {[]Edit{{Append, "", fromText(t, "- four")}}, text + "\n\n- four"},
		"several":          {[]Edit{{Replace, names[3].Name, fromText(t, "3")}, {InsertAfter, names[3].Name, fromText(t, "4")}, {Replace, names[0].Name, Doc{}}}, "one\n\ntwo\n\n3\n\n4"},
		"another's number": {[]Edit{{Replace, "9:" + identified(names[2].Name), fromText(t, "2")}}, "# Plan\n\none\n\n2\n\nthree"},
		"reads as it did":  {[]Edit{{Replace, names[1].Name, fromText(t, "one")}, {Replace, names[2].Name, fromText(t, "2")}}, "# Plan\n\none\n\n2\n\nthree"},
	} {
		d := fromText(t, text)
		next, applied, made := swapped(t, d, planned(t, d, tc.edits...))
		if got := next.Markdown(nil); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
		back, _, _ := swapped(t, next, Undo(made))
		if got := back.Markdown(nil); got != text {
			t.Errorf("%s: undone it reads %q", name, got)
		}
		if len(applied) == 0 {
			t.Errorf("%s: no steps", name)
		}
	}
}

func TestAnEditOfABlockThatChangedNamesIt(t *testing.T) {
	d := fromText(t, "one\n\nsame\n\nsame")
	names := d.Outline(nil)
	now := fromText(t, "one!\n\nsame\n\nsame\n\nsame")
	_, err := now.Plan([]Edit{{Replace, names[0].Name, Doc{}}, {Replace, names[1].Name, Doc{}}})
	var changed *ErrChanged
	if !errors.As(err, &changed) || !slices.Equal(changed.Blocks, []string{names[0].Name, names[1].Name}) {
		t.Errorf("got %v, want both blocks named: one reads otherwise, of the other there are three now", err)
	}
}

// Of several blocks that read the same the one named is changed.
func TestBlocksThatReadTheSameAreToldApart(t *testing.T) {
	d := fromText(t, "same\n\nx\n\nsame")
	next, _, _ := swapped(t, d, planned(t, d, Edit{Replace, d.Outline(nil)[2].Name, fromText(t, "last")}))
	if got := next.Markdown(nil); got != "same\n\nx\n\nlast" {
		t.Errorf("got %q", got)
	}
}

// The first text of a document takes the place of its empty paragraph,
// and a document that loses its last block keeps an empty one.
func TestAnEmptyDocument(t *testing.T) {
	next, _, made := swapped(t, Empty(), planned(t, Empty(), Edit{Append, "", fromText(t, "# Hi\n\nthere")}))
	if got := next.Markdown(nil); got != "# Hi\n\nthere" || next.node.ChildCount() != 2 {
		t.Errorf("got %q in %d blocks", got, next.node.ChildCount())
	}
	back, _, _ := swapped(t, next, Undo(made))
	if !back.blank() {
		t.Errorf("undone it reads %s", treeText(t, back))
	}
	one := fromText(t, "only")
	none, _, _ := swapped(t, one, planned(t, one, Edit{Replace, one.Outline(nil)[0].Name, Doc{}}))
	if !none.blank() {
		t.Errorf("without its block it reads %s", treeText(t, none))
	}
}

// What people write beside a change does not stand in its way; what they
// write in it does, and the change's own mark goes with it.
func TestUndoBesideOthers(t *testing.T) {
	d := fromText(t, "one\n\ntwo\n\nthree")
	next, _, made := swapped(t, d, planned(t, d, Edit{Replace, d.Outline(nil)[1].Name, fromText(t, "2a\n\n2b")}))

	typed := jsontext.Value(`[{"stepType":"replace","from":1,"to":1,"slice":{"content":[{"type":"text","text":"zero "}]}}]`)
	beside, applied, err := next.Commit(t.Context(), nil, typed, wide)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := Moved([]Range{made[0].At}, []jsontext.Value{applied})
	if err != nil {
		t.Fatal(err)
	}
	now := []Swap{{At: moved[0], Old: made[0].Old, New: made[0].New}}
	if got := beside.Kept(now); len(got) != 2 {
		t.Errorf("%d blocks are as written, want both", len(got))
	}
	back, _, _ := swapped(t, beside, Undo(now))
	if got := back.Markdown(nil); got != "zero one\n\ntwo\n\nthree" {
		t.Errorf("undone it reads %q", got)
	}

	within := jsontext.Value(`[{"stepType":"replace","from":6,"to":6,"slice":{"content":[{"type":"text","text":"!"}]}}]`)
	touched, applied, err := next.Commit(t.Context(), nil, within, wide)
	if err != nil {
		t.Fatal(err)
	}
	moved, err = Moved([]Range{made[0].At}, []jsontext.Value{applied})
	if err != nil {
		t.Fatal(err)
	}
	now = []Swap{{At: moved[0], Old: made[0].Old, New: made[0].New}}
	_, _, err = touched.Swapped(Undo(now))
	var changed *ErrChanged
	if !errors.As(err, &changed) || !slices.Equal(changed.Blocks, []string{"2"}) {
		t.Errorf("got %v, want block 2 named", err)
	}
	if got := touched.Kept(now); len(got) != 1 {
		t.Errorf("%d blocks are as written, want the one nobody touched", len(got))
	}
}

func TestSwapsReadBackAsStored(t *testing.T) {
	d := fromText(t, "one\n\ntwo")
	swaps := planned(t, d, Edit{Replace, d.Outline(nil)[0].Name, Doc{}}, Edit{Append, "", fromText(t, "three")})
	raw, err := WriteSwaps(swaps)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadSwaps(raw, []Range{swaps[0].At, swaps[1].At})
	if err != nil {
		t.Fatal(err)
	}
	next, _, _ := swapped(t, d, got)
	if next.Markdown(nil) != "two\n\nthree" || !got[0].New.None() || !got[1].Old.None() {
		t.Errorf("read back they make %q", next.Markdown(nil))
	}
}
