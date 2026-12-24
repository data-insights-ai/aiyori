// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package engine reads and changes the tree of a document: it checks one
// against the editor's schema, moves the steps of a commit over those that
// came first and applies them within bounds, and writes Markdown
// (docs/explanation/documents-and-polls.md, "Writing together"). It is the
// only package that knows prosemirror-go.
package engine

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"time"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

// SchemaVersion numbers what a document may hold: a new node, mark or
// attribute in schema.json raises it, and only a new minor may add one.
const SchemaVersion = 2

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
	// maxKeys is how many names one object of a tree or step holds; the
	// editor's have at most ten. The parser compares each with all before.
	maxKeys = 32
	// DefaultCommitBytes is how large the steps of one commit may be.
	DefaultCommitBytes = 256 << 10
	// DefaultTime is how long applying one commit may take.
	DefaultTime = time.Second
)

// ErrRefused is a commit or tree that breaks a rule; its text says which,
// in words a person can read, and holds nothing of the document.
var ErrRefused = errors.New("documents: refused")

// ErrBehind is a commit that takes too long to move over those since: its
// sender moves it itself and sends it again.
var ErrBehind = errors.New("documents: too far behind")

// schemaJSON is the web editor's schema, written by its test
// (web/src/features/documents/together/together.test.ts).
//
//go:embed schema.json
var schemaJSON []byte

var schema = prosemirror.MustSchema(schemaJSON)

// Limits bound a document. A commit that shrinks one past its bound is taken.
type Limits struct {
	Bytes, Blocks int
	// Commit bounds the bytes of one commit; zero is DefaultCommitBytes.
	Commit int
	// LiveBlock says why a live block of this kind and parameters may not be
	// added; nil lets none in.
	LiveBlock func(kind string, params map[string]any) error
	// LiveBlocks bounds all live blocks together, MostLive those of a kind;
	// zero, or nil, is no bound.
	LiveBlocks int
	MostLive   func(kind string) int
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
	if err := shape(raw); err != nil {
		return Doc{}, err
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
// whole (ErrRefused); one made on an older version that runs out of time is
// ErrBehind.
func (d Doc) Commit(ctx context.Context, since []jsontext.Value, steps jsontext.Value, l Limits) (Doc, jsontext.Value, error) {
	late := refuse("the change takes too long to apply")
	if len(since) > 0 {
		late = ErrBehind
	}
	c := clock{ctx: ctx, deadline: time.Now().Add(cmp.Or(l.Time, DefaultTime)), late: late}
	if len(steps) > cmp.Or(l.Commit, DefaultCommitBytes) {
		return Doc{}, nil, refuse("the change is too large")
	}
	own, err := stepsOf(steps)
	if err != nil {
		return Doc{}, nil, err
	}
	maps := make([]*prosemirror.StepMap, 0, len(own)+len(since))
	for _, s := range slices.Backward(own) {
		maps = append(maps, s.StepMap().Invert())
	}
	for _, raw := range since {
		if err := c.check(); err != nil {
			return Doc{}, nil, err
		}
		others, err := schema.ParseSteps(raw)
		if err != nil {
			return Doc{}, nil, fmt.Errorf("documents/engine: read a stored commit: %w", err)
		}
		for _, s := range others {
			maps = append(maps, s.StepMap())
		}
	}
	next, applied, err := move(c, d.node, own, prosemirror.NewMapping(maps))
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

// stepsOf reads the steps of a commit as someone sent it.
func stepsOf(raw jsontext.Value) ([]prosemirror.Step, error) {
	if err := shape(raw); err != nil {
		return nil, err
	}
	if nul(raw) {
		return nil, refuse("a text holds a character no text may hold")
	}
	steps, err := schema.ParseSteps(raw)
	if err != nil {
		return nil, refuse("steps the editor does not make")
	}
	if len(steps) == 0 || len(steps) > MaxSteps {
		return nil, refuse(fmt.Sprintf("a commit has 1 to %d steps", MaxSteps))
	}
	return steps, nil
}

// clock stops a commit whose caller is gone or whose time is up. It is asked
// between two steps, as one step is short whatever its size, and a commit
// of hostile ones is not.
type clock struct {
	ctx      context.Context
	deadline time.Time
	late     error
}

func (c clock) check() error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	if time.Now().After(c.deadline) {
		return c.late
	}
	return nil
}

// move applies own to doc, each moved through mapping, which undoes own
// and holds the others' steps.
func move(c clock, doc prosemirror.Doc, own []prosemirror.Step, mapping *prosemirror.Mapping) (prosemirror.Doc, []prosemirror.Step, error) {
	applied := make([]prosemirror.Step, 0, len(own))
	for i, s := range own {
		back := len(own) - i
		next, moved, err := moveStep(c, doc, s, mapping.Slice(back, len(mapping.Maps())))
		if err != nil {
			return nil, nil, err
		}
		if moved == nil {
			continue
		}
		doc = next
		applied = append(applied, moved)
		mapping.AppendMap(moved.StepMap(), back-1)
	}
	return doc, applied, nil
}

// moveSet is moveStep of a set of marks, which undo makes: it holds any
// number of steps, so each of them is held to the clock; the set fits as a
// whole or not at all, as in MarkSetStep.Apply.
func moveSet(c clock, doc prosemirror.Doc, set *prosemirror.MarkSetStep, over *prosemirror.Mapping) (prosemirror.Doc, prosemirror.Step, error) {
	out := make([]prosemirror.Step, 0, len(set.Steps))
	for _, one := range set.Steps {
		if err := c.check(); err != nil {
			return nil, nil, err
		}
		moved := one.Map(over)
		if moved == nil {
			continue
		}
		next, err := applyStep(doc, moved)
		if err != nil || next == nil {
			return nil, nil, err
		}
		doc, out = next, append(out, moved)
	}
	if len(out) == 0 {
		return nil, nil, nil
	}
	return doc, &prosemirror.MarkSetStep{Steps: out}, nil
}

// moveStep moves s and applies it; it returns no step when s no longer
// fits.
func moveStep(c clock, doc prosemirror.Doc, s prosemirror.Step, over *prosemirror.Mapping) (prosemirror.Doc, prosemirror.Step, error) {
	if set, ok := s.(*prosemirror.MarkSetStep); ok {
		return moveSet(c, doc, set, over)
	}
	if err := c.check(); err != nil {
		return nil, nil, err
	}
	moved := s.Map(over)
	if moved == nil {
		return nil, nil, nil
	}
	next, err := applyStep(doc, moved)
	if err != nil || next == nil {
		return nil, nil, err
	}
	return next, moved, nil
}

// applyStep is doc after s, nil when s no longer fits.
func applyStep(doc prosemirror.Doc, s prosemirror.Step) (prosemirror.Doc, error) {
	next, err := s.Apply(doc)
	if prosemirror.IsStepFailed(err) {
		return nil, nil
	}
	if err != nil {
		return nil, refuse("steps the editor does not make")
	}
	return next, nil
}

// nul reports whether a string of the JSON holds a NUL, which JSON writes
// escaped alone and PostgreSQL keeps in no text.
func nul(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		if i++; bytes.HasPrefix(raw[i:], []byte("u0000")) {
			return true
		}
	}
	return false
}

func refuse(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }

// shape refuses JSON that no tree or step has and that would cost the
// parser, which calls itself per level and compares each name of an object
// with those before it: nested deeper than any tree within MaxDepth, or an
// object of more than maxKeys names.
func shape(raw []byte) error {
	var keys [maxNesting + 1]int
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
				return refuse("blocks lie too deep in each other")
			}
			keys[depth] = 0
		case c == '}' || c == ']':
			depth = max(0, depth-1)
		case c == ':':
			if keys[depth]++; keys[depth] > maxKeys {
				return refuse("steps the editor does not make")
			}
		}
	}
	return nil
}
