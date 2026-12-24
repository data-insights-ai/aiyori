// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// MaxChanges is how many blocks one call changes at most: each may take a
// step of the commit.
const MaxChanges = 50

// Block is a block that lies in no other, as an edit names it.
type Block struct {
	// Name says which it is and what it reads (nameOf), so an edit made on
	// a text that changed meanwhile finds its block or none.
	Name string
	// Number is its place, the first being 1.
	Number int
	// Type is the editor's name of what it is.
	Type string
	// Markdown is its text.
	Markdown string
}

// Outline are the blocks of d in their order.
func (d Doc) Outline(operations Operations) []Block {
	nodes := d.children()
	names := namesOf(nodes)
	out := make([]Block, len(nodes))
	for i, n := range nodes {
		out[i] = Block{Name: names[i], Number: i + 1, Type: n.Type().Name(), Markdown: docOf(nodes[i : i+1]).Markdown(operations)}
	}
	return out
}

// namesOf name blocks by their number and a digest of what they hold; of
// several that read the same, also which of how many it is. The number is
// for who reads it and is not compared.
func namesOf(nodes []*node) []string {
	digests, count, seen := make([]string, len(nodes)), map[string]int{}, map[string]int{}
	for i, n := range nodes {
		raw, _ := n.MarshalJSON() // writes what the parser read
		sum := sha256.Sum256(raw)
		digests[i] = hex.EncodeToString(sum[:8])
		count[digests[i]]++
	}
	out := make([]string, len(nodes))
	for i, digest := range digests {
		seen[digest]++
		out[i] = fmt.Sprintf("%d:%s", i+1, digest)
		if count[digest] > 1 {
			out[i] += fmt.Sprintf(":%d/%d", seen[digest], count[digest])
		}
	}
	return out
}

// Op is what an edit does with a block.
type Op string

// What an edit does: Replace puts blocks in a block's place, none to delete
// it; InsertAfter puts them behind it, or at the start without one; Append
// puts them at the end.
const (
	Replace     Op = "replace"
	InsertAfter Op = "insertAfter"
	Append      Op = "append"
)

// Edit changes one block by its name; New are the blocks it writes.
type Edit struct {
	Op    Op
	Block string
	New   Doc
}

// Swap puts New where Old stands: blocks that lie in no other, in the range
// At of the editor's positions. Old or New may hold none; the zero Doc.
type Swap struct {
	At       Range
	Old, New Doc
}

// ErrChanged is an edit of blocks that read otherwise by now; it names them
// by their numbers, or as the caller did.
type ErrChanged struct{ Blocks []string }

func (e *ErrChanged) Error() string {
	return "documents: blocks changed since: " + strings.Join(e.Blocks, ", ")
}

// Plan finds the blocks edits name in d and says what goes where, in the
// document's order; *ErrChanged for those that are not there as named.
func (d Doc) Plan(edits []Edit) ([]Swap, error) {
	if len(edits) == 0 || len(edits) > MaxChanges {
		return nil, refuse(fmt.Sprintf("an edit changes 1 to %d blocks", MaxChanges))
	}
	nodes := d.children()
	at, starts := map[string]int{}, startsOf(nodes)
	for i, name := range namesOf(nodes) {
		at[identified(name)] = i
	}
	replaced, inserted := map[int][]*node{}, map[int][]*node{}
	var missing []string
	for _, e := range edits {
		i, ok := at[identified(e.Block)]
		if e.Op != Append && (e.Op != InsertAfter || e.Block != "") && !ok {
			missing = append(missing, e.Block)
			continue
		}
		if err := place(e, i, len(nodes), replaced, inserted); err != nil {
			return nil, err
		}
	}
	if len(missing) > 0 {
		return nil, &ErrChanged{Blocks: missing}
	}
	if d.blank() && len(replaced) == 0 {
		// The empty paragraph every document starts from is no text to keep.
		replaced[0], inserted = slices.Concat(inserted[-1], inserted[0]), nil
	}
	return swapsOf(nodes, starts, replaced, inserted), nil
}

// place notes e of the block at i among of blocks.
func place(e Edit, i, of int, replaced, inserted map[int][]*node) error {
	fresh := e.New.children()
	switch e.Op {
	case Replace:
		if _, twice := replaced[i]; twice {
			return refuse("an edit replaces a block once")
		}
		replaced[i] = fresh
		return nil
	case InsertAfter:
		if e.Block == "" {
			i = -1
		}
	case Append:
		i = of - 1
	default:
		return refuse("an edit is replace, insertAfter or append")
	}
	if len(fresh) == 0 {
		return refuse("there is no text to insert")
	}
	inserted[i] = append(inserted[i], fresh...)
	return nil
}

func swapsOf(nodes []*node, starts []int, replaced, inserted map[int][]*node) []Swap {
	var out []Swap
	for i := -1; i < len(nodes); i++ {
		if fresh, ok := replaced[i]; ok {
			out = append(out, Swap{At: Range{starts[i], starts[i+1]}, Old: docOf(nodes[i : i+1]), New: docOf(fresh)})
		}
		if fresh := inserted[i]; len(fresh) > 0 {
			out = append(out, Swap{At: Range{starts[i+1], starts[i+1]}, New: docOf(fresh)})
		}
	}
	return out
}

// within are the blocks whose start and end r names, from and to being the
// same for a place between two; false when it cuts one.
func within(starts []int, r Range) (from, to int, ok bool) {
	from, there := slices.BinarySearch(starts, r.From)
	to, ends := slices.BinarySearch(starts, r.To)
	return from, to, there && ends && from <= to
}

// near is the number of the block at r's start, or of the last.
func near(starts []int, r Range) string {
	i, there := slices.BinarySearch(starts, r.From)
	if there {
		i++
	}
	return fmt.Sprint(max(1, min(i, len(starts)-1)))
}

// startsOf is where each block starts, and where the last ends.
func startsOf(nodes []*node) []int {
	out := make([]int, 1, len(nodes)+1)
	for i, n := range nodes {
		out = append(out, out[i]+n.NodeSize())
	}
	return out
}

func sizeOf(nodes []*node) int { return startsOf(nodes)[len(nodes)] }

func sameNodes(a, b []*node) bool { return slices.EqualFunc(a, b, (*node).Eq) }

// identified is a block's name without its number.
func identified(name string) string {
	_, id, _ := strings.Cut(name, ":")
	return id
}

// children are the blocks of d that lie in no other; none for the zero Doc.
func (d Doc) children() []*node {
	if d.node == nil {
		return nil
	}
	return d.node.Content().Nodes()
}

// blank reports whether d is what every document starts from.
func (d Doc) blank() bool { return d.node != nil && d.node.Eq(Empty().node) }

// None reports whether d holds no block at all, not even an empty one.
func (d Doc) None() bool { return d.node == nil }

func docOf(nodes []*node) Doc {
	if len(nodes) == 0 {
		return Doc{}
	}
	// The top node has no attributes that could be refused.
	n, err := schema.Top().Create(nil, nodes)
	if err != nil {
		panic("documents/engine: " + err.Error())
	}
	return Doc{node: n}
}
