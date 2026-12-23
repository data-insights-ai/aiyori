// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package engine reads and changes the tree of a document: it checks one
// against the editor's schema, moves the steps of a commit over those that
// came first and applies them within bounds, and writes Markdown
// (docs/explanation/documents-and-polls.md, "Writing together"). It is the
// only package that knows prosemirror-go.
package engine

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

// SchemaVersion numbers what a document may hold: a new node, mark or
// attribute in schema.json raises it, and only a new minor may add one.
const SchemaVersion = 1

// The bounds of one commit; those of a document are Limits.
const (
	// MaxSteps is how many steps a commit holds at most; the web app sends
	// at most 100.
	MaxSteps = 200
	// MaxDepth is how deep blocks may lie in each other.
	MaxDepth = 32
	// maxNesting is the JSON nesting of the deepest tree within a step:
	// an object and its content list per block, the text with its marks'
	// attributes and the step around it.
	maxNesting = 2*MaxDepth + 12
	// DefaultTime is how long applying one commit may take.
	DefaultTime = time.Second
)

// ErrRefused is a commit or tree that breaks a rule; its text says which,
// in words a person can read, and holds nothing of the document.
var ErrRefused = errors.New("documents: refused")

// schemaJSON is the web editor's schema, written by its test
// (web/src/features/documents/together/together.test.ts).
//
//go:embed schema.json
var schemaJSON []byte

var schema = prosemirror.MustSchema(schemaJSON)

// Limits bound a document. A commit that shrinks one past its bound is taken.
type Limits struct {
	Bytes, Blocks int
	// Time bounds applying one commit; zero is DefaultTime.
	Time time.Duration
}

// Doc is a document's tree. It never changes; a commit makes a new one.
type Doc struct{ node prosemirror.Doc }

// Empty is what every document starts from.
func Empty() Doc {
	d, err := schema.ParseDoc([]byte(`{"type":"doc","content":[{"type":"paragraph"}]}`))
	if err != nil {
		panic("documents/engine: " + err.Error()) // only a wrong schema file
	}
	return Doc{node: d}
}

// Read reads a stored tree. It does not hold it to Limits, which an admin
// may have lowered since.
func Read(raw []byte) (Doc, error) {
	if tooDeep(raw) {
		return Doc{}, refuse("blocks lie too deep in each other")
	}
	d, err := schema.ParseDoc(raw)
	if err != nil {
		return Doc{}, fmt.Errorf("documents/engine: read the document: %w", err)
	}
	return Doc{node: d}, nil
}

// JSON is the tree as the browser writes it.
func (d Doc) JSON() ([]byte, error) { return prosemirror.MarshalDoc(d.node) }

// Blocks is how many blocks the document holds.
func (d Doc) Blocks() int { return d.node.Blocks() }

// Commit moves steps, made on the document before since, over since, and
// applies to d, which holds since, what still fits; it returns the new
// document and the steps as applied, "[]" when none fits any more. The rule
// is the browser's (moveOver in web/src/features/documents/together): every
// browser drops the same steps. A commit that breaks a rule is refused as a
// whole (ErrRefused).
func (d Doc) Commit(ctx context.Context, since []json.RawMessage, steps json.RawMessage, l Limits) (Doc, json.RawMessage, error) {
	deadline := time.Now().Add(cmp.Or(l.Time, DefaultTime))
	if tooDeep(steps) {
		return Doc{}, nil, refuse("blocks lie too deep in each other")
	}
	own, err := schema.ParseSteps(steps)
	if err != nil {
		return Doc{}, nil, refuse("steps the editor does not make")
	}
	if len(own) == 0 || len(own) > MaxSteps {
		return Doc{}, nil, refuse(fmt.Sprintf("a commit has 1 to %d steps", MaxSteps))
	}
	maps := make([]*prosemirror.StepMap, 0, len(own)+len(since))
	for i := len(own) - 1; i >= 0; i-- {
		maps = append(maps, own[i].StepMap().Invert())
	}
	for _, raw := range since {
		others, err := schema.ParseSteps(raw)
		if err != nil {
			return Doc{}, nil, fmt.Errorf("documents/engine: read a stored commit: %w", err)
		}
		for _, s := range others {
			maps = append(maps, s.StepMap())
		}
	}
	next, applied, err := move(ctx, d.node, own, prosemirror.NewMapping(maps), deadline)
	if err != nil {
		return Doc{}, nil, err
	}
	if err := check(d.node, next, l); err != nil {
		return Doc{}, nil, err
	}
	out, err := prosemirror.MarshalSteps(applied)
	if err != nil {
		return Doc{}, nil, fmt.Errorf("documents/engine: write the steps: %w", err)
	}
	return Doc{node: next}, out, nil
}

// move applies own to doc, each moved through mapping, which undoes own
// and holds the others' steps. It looks at the clock between two steps, as
// one step is short whatever its size, and a commit of hostile ones is not.
func move(
	ctx context.Context, doc prosemirror.Doc, own []prosemirror.Step, mapping *prosemirror.Mapping, deadline time.Time,
) (prosemirror.Doc, []prosemirror.Step, error) {
	applied := make([]prosemirror.Step, 0, len(own))
	for i, s := range own {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if time.Now().After(deadline) {
			return nil, nil, refuse("the change takes too long to apply")
		}
		back := len(own) - i
		moved := s.Map(mapping.Slice(back, len(mapping.Maps())))
		if moved == nil {
			continue
		}
		next, err := moved.Apply(doc)
		if prosemirror.IsStepFailed(err) {
			continue
		}
		if err != nil {
			return nil, nil, refuse("steps the editor does not make")
		}
		doc = next
		applied = append(applied, moved)
		mapping.AppendMap(moved.StepMap(), back-1)
	}
	return doc, applied, nil
}

func refuse(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }

// tooDeep reports JSON nested deeper than any tree within MaxDepth, before a
// parser that calls itself per level reads it.
func tooDeep(raw []byte) bool {
	depth, quoted := 0, false
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{' || c == '[':
			if depth++; depth > maxNesting {
				return true
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	return false
}
