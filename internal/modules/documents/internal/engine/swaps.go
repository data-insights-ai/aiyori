// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

// Standing is swaps with Old as d reads in their place now; *ErrChanged
// for those whose blocks are gone.
func (d Doc) Standing(swaps []Swap) ([]Swap, error) {
	starts, nodes := startsOf(d.children()), d.children()
	out := slices.Clone(swaps)
	var gone []string
	for i, s := range swaps {
		from, to, ok := within(starts, s.At)
		if !ok || from == to && len(s.Old.children()) > 0 {
			gone = append(gone, near(starts, s.At))
			continue
		}
		out[i].Old = docOf(nodes[from:to])
	}
	if len(gone) > 0 {
		return nil, &ErrChanged{Blocks: gone}
	}
	return out, nil
}

// TextAbove is the start of the nearest text above a place between blocks,
// at most limit characters of it; "" where there is none.
func (d Doc) TextAbove(at, limit int) string {
	nodes := d.children()
	starts := startsOf(nodes)
	for i, n := range slices.Backward(nodes) {
		if starts[i+1] > at {
			continue
		}
		var words strings.Builder
		read := func(n *node) {
			if n.IsTextblock() {
				words.WriteByte(' ')
			}
			if n.IsText() && words.Len() < 8*limit {
				words.WriteString(n.Text())
			}
		}
		read(n)
		n.Descendants(func(n *node, _ int, _ *node, _ int) bool {
			read(n)
			return true
		})
		if text := []rune(strings.Join(strings.Fields(words.String()), " ")); len(text) > 0 {
			return string(text[:min(limit, len(text))])
		}
	}
	return ""
}

// Digest says what swaps take away and put there, for who decides on them.
func Digest(swaps []Swap) (string, error) {
	raw, err := WriteSwaps(swaps)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16]), nil
}

// Shown is Standing for swaps someone decided on as digest (Digest) says;
// *ErrChanged for all of them when their blocks read otherwise by now.
func (d Doc) Shown(swaps []Swap, digest string) ([]Swap, error) {
	out, err := d.Standing(swaps)
	if err != nil {
		return nil, err
	}
	now, err := Digest(out)
	if err != nil {
		return nil, err
	}
	if now == digest {
		return out, nil
	}
	starts := startsOf(d.children())
	var changed []string
	for _, s := range out {
		if n := near(starts, s.At); !slices.Contains(changed, n) {
			changed = append(changed, n)
		}
	}
	return nil, &ErrChanged{Blocks: changed}
}

// Swapped is d with every swap made, the steps that lead there and the
// swaps where New stands now, by which Undo takes them back. *ErrChanged
// for blocks that no longer read as Old.
func (d Doc) Swapped(swaps []Swap) (jsontext.Value, []Swap, error) {
	out := slices.Clone(swaps)
	slices.SortStableFunc(out, func(a, b Swap) int { return cmp.Compare(a.At.From, b.At.From) })
	nodes := d.children()
	starts := startsOf(nodes)
	var changed []string
	froms, tos := make([]int, len(out)), make([]int, len(out))
	for i, s := range out {
		from, to, ok := within(starts, s.At)
		if !ok || !sameNodes(nodes[from:to], s.Old.children()) || i > 0 && from < tos[i-1] {
			changed = append(changed, near(starts, s.At))
			continue
		}
		froms[i], tos[i] = from, to
	}
	if len(changed) > 0 {
		return nil, nil, &ErrChanged{Blocks: changed}
	}
	// From the end, so that what stands before keeps its place; a step of
	// each, so that comments between and within them stay on their words.
	var steps []prosemirror.Step
	for i, s := range slices.Backward(out) {
		next := slices.Concat(nodes[:froms[i]], s.New.children(), nodes[tos[i]:])
		if len(next) == 0 {
			next = Empty().children()
		}
		if step := prosemirror.RestoreStep(docOf(nodes).node, docOf(next).node); step != nil {
			steps = append(steps, step)
		}
		nodes = next
	}
	moved := 0
	for i, s := range out {
		from := s.At.From + moved
		out[i].At = Range{from, from + sizeOf(s.New.children())}
		moved += sizeOf(s.New.children()) - (s.At.To - s.At.From)
	}
	if len(steps) == 0 {
		return nil, out, nil
	}
	raw, err := prosemirror.MarshalSteps(steps)
	if err != nil {
		return nil, nil, fmt.Errorf("documents/engine: write the steps: %w", err)
	}
	return raw, out, nil
}

// Wrote names the blocks swaps, in the order Plan has them, put into d, as
// it reads with them.
func (d Doc) Wrote(swaps []Swap) []string {
	nodes := d.children()
	starts := startsOf(nodes)
	var next []*node
	var fresh []int
	kept := 0
	for _, s := range swaps {
		from, to, _ := within(starts, s.At)
		next = append(next, nodes[kept:from]...)
		for _, n := range s.New.children() {
			fresh, next = append(fresh, len(next)), append(next, n)
		}
		kept = to
	}
	names := namesOf(append(next, nodes[kept:]...))
	out := make([]string, len(fresh))
	for i, at := range fresh {
		out[i] = names[at]
	}
	return out
}

// Undo are the swaps that take made ones back.
func Undo(made []Swap) []Swap {
	out := make([]Swap, len(made))
	for i, s := range made {
		out[i] = Swap{At: s.At, Old: s.New, New: s.Old}
	}
	return out
}

// Kept are the ranges of the blocks made swaps wrote that d still reads as
// written.
func (d Doc) Kept(made []Swap) []Range {
	nodes := d.children()
	starts := startsOf(nodes)
	var out []Range
	for _, s := range made {
		wrote := s.New.children()
		for i, n := range nodes {
			if starts[i] >= s.At.From && starts[i+1] <= s.At.To && slices.ContainsFunc(wrote, n.Eq) {
				out = append(out, Range{starts[i], starts[i+1]})
			}
		}
	}
	return out
}

// swapText is what a Swap puts where, as stored; its place moves with
// every commit and is stored beside it.
type swapText struct {
	Old jsontext.Value `json:"old,omitempty"`
	New jsontext.Value `json:"new,omitempty"`
}

// WriteSwaps is the text of swaps without their places, for the store.
func WriteSwaps(swaps []Swap) (jsontext.Value, error) {
	out := make([]swapText, len(swaps))
	for i, s := range swaps {
		for _, side := range []struct {
			doc Doc
			to  *jsontext.Value
		}{{s.Old, &out[i].Old}, {s.New, &out[i].New}} {
			if side.doc.None() {
				continue
			}
			raw, err := side.doc.JSON()
			if err != nil {
				return nil, fmt.Errorf("documents/engine: write an edit: %w", err)
			}
			*side.to = raw
		}
	}
	return json.Marshal(out)
}

// ReadSwaps reads what WriteSwaps wrote, each at its place.
func ReadSwaps(raw jsontext.Value, at []Range) ([]Swap, error) {
	var in []swapText
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("documents/engine: read an edit: %w", err)
	}
	if len(in) != len(at) {
		return nil, fmt.Errorf("documents/engine: an edit has %d changes at %d places", len(in), len(at))
	}
	out := make([]Swap, len(in))
	for i, s := range in {
		out[i].At = at[i]
		for _, side := range []struct {
			raw jsontext.Value
			to  *Doc
		}{{s.Old, &out[i].Old}, {s.New, &out[i].New}} {
			if len(side.raw) == 0 {
				continue
			}
			doc, err := Read(side.raw)
			if err != nil {
				return nil, err
			}
			*side.to = doc
		}
	}
	return out, nil
}
