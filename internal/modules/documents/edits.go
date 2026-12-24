// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

const (
	// MaxSuggestions is how many suggestions wait in a document at most.
	MaxSuggestions = 20
	// maxEdits is how many edits of automation a document keeps, for their
	// mark and their undo; the oldest go first.
	maxEdits = 100
	// maxEditBytes is how much text the suggestions of a document have
	// before no other is taken, and its edits in effect before older ones
	// go: whoever reads the document reads them all.
	maxEditBytes = 2 << 20
)

// Block is a block that lies in no other, by whose name an edit changes it.
type Block = engine.Block

// Op is what an edit does with a block, by the block's name.
type Op = engine.Op

// What an edit does (engine.Op).
const (
	OpReplace     = engine.Replace
	OpInsertAfter = engine.InsertAfter
	OpAppend      = engine.Append
)

// BlockEdit changes one block of a document: Block is its name as
// Service.Outline gives it, Markdown what is written, "" to delete a block
// that is replaced.
type BlockEdit struct {
	Op       Op
	Block    string
	Markdown string
}

// Run is the run of automation that writes. The caller's own code fills
// it, never a client.
type Run struct {
	// ID is an assistant's answer (its message) or a workflow's run.
	ID uuid.UUID
	// For is the person it writes for: for nobody, or for one who may not
	// post in the conversation, it only suggests.
	For uuid.UUID
	// Propose makes it a suggestion in any conversation (a workflow's own
	// setting).
	Propose bool
	// Material is what the run read: a URL or mention only text in it
	// carries that no person who may post wrote is foreign.
	Material []foreign.Material
	// Cause is the workflow run it comes from, if one: automation, also
	// when a person's own workflow writes as them.
	Cause Cause
	// Automation marks the message of a document a person's own workflow
	// creates as them; nil for every other.
	Automation *chat.Automation
}

// NewEdit is an edit by blocks and Markdown. Ref names it: the same one
// sent again changes nothing more.
type NewEdit struct {
	DocumentID uuid.UUID
	Ref        uuid.UUID
	Edits      []BlockEdit
	Run        Run
}

// Edited is what became of a NewEdit: InEffect with the document as it is
// then, or a suggestion that waits for a person, with what made it one.
type Edited struct {
	Document Document
	// EditID is the edit of automation, to undo or decide; zero for a
	// person's, whose commit is their own.
	EditID   uuid.UUID
	InEffect bool
	// Rejected is an edit sent again whose suggestion a person rejected:
	// nothing waits any more.
	Rejected bool
	Foreign  []foreign.Found
}

// Edit is a change by automation as stored: a suggestion that waits, or
// one in effect, kept with the blocks it replaced for its undo.
type Edit struct {
	ID         uuid.UUID
	DocumentID uuid.UUID
	ChannelID  uuid.UUID
	Suggested  bool
	// Rejected is a suggestion a person rejected, kept without its text so
	// that the same edit sent again does not bring it back.
	Rejected bool
	// By wrote it, For is the person it was for and AcceptedBy who took a
	// suggestion; zero for none and once the account is erased.
	By, For, AcceptedBy uuid.UUID
	RunID               uuid.UUID
	Cause               Cause
	Foreign             []foreign.Found
	At                  time.Time
	// Version is the document's that Places are of: where each change of
	// Text (engine.WriteSwaps) stands.
	Version int
	Places  []Range
	Text    jsontext.Value
}

// Outline are the blocks of a document, by whose names edits change it.
func (s *Service) Outline(tree engine.Doc) []Block { return tree.Outline(s.live.Operation) }

// Blocks are the Outline of a document for a caller who reads it.
func (s *Service) Blocks(ctx context.Context, id uuid.UUID) ([]Block, error) {
	t, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.Outline(t.Tree), nil
}

// Edit changes a document by blocks and Markdown as the caller. A person's
// edit is in effect. Automation's is by the conversation's autonomy, unless
// it carries foreign input, which makes it a suggestion everywhere
// (docs/explanation/documents-and-polls.md, "Autonomy"). ErrChanged names
// blocks that read otherwise by now.
func (s *Service) Edit(ctx context.Context, in NewEdit) (Edited, error) { return s.edit(ctx, in, nil) }

// edit is Edit for a caller who read the Markdown of in already, as read
// has it, nil for none.
func (s *Service) edit(ctx context.Context, in NewEdit, read []engine.Edit) (Edited, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Edited{}, err
	}
	d, err := s.editable(ctx, in.DocumentID)
	if err != nil {
		return Edited{}, err
	}
	if in.Ref == (uuid.UUID{}) {
		return Edited{}, fmt.Errorf("%w: an edit has an id of its own", ErrInvalidInput)
	}
	if done, known, err := s.known(ctx, p.UserID, d, in.Ref); known || err != nil {
		return done, err
	}
	pol, err := s.effective(ctx)
	if err != nil {
		return Edited{}, err
	}
	if read == nil {
		if read, err = s.written(ctx, p.UserID, in.Edits, pol.Limits); err != nil {
			return Edited{}, err
		}
	}
	automation, err := s.writesItself(ctx, p.UserID, in.Run)
	if err != nil {
		return Edited{}, err
	}
	w := writing{by: p.UserID, in: in, edits: read, limits: pol.Limits, inEffect: true}
	if automation {
		if err := s.judged(ctx, d, &w); err != nil {
			return Edited{}, err
		}
		w.kept = true
	}
	out, err := s.write(ctx, w)
	if err == nil && automation {
		s.recordEdit(ctx, p, d.ChannelID, w, out)
	}
	return out, err
}

// writing is an edit on its way into a document.
type writing struct {
	by     uuid.UUID
	in     NewEdit
	edits  []engine.Edit
	limits Limits
	// kept is an edit of automation, which is stored for its mark and undo.
	kept     bool
	inEffect bool
	foreign  []foreign.Found
}

// write makes w or keeps it as a suggestion, also while others write.
func (s *Service) write(ctx context.Context, w writing) (Edited, error) {
	for range maxTries {
		out, err := s.attempt(ctx, w)
		again := errors.Is(err, errMoved) || errors.Is(err, ErrTaken)
		if !again && !errors.Is(err, ErrChanged) {
			return out, err
		}
		// The same edit sent twice at once: the other one got in.
		d, e := s.store.Document(ctx, w.in.DocumentID)
		if e != nil {
			return Edited{}, e
		}
		if done, known, e := s.known(ctx, w.by, d, w.in.Ref); known || e != nil {
			return done, e
		}
		if !again {
			return Edited{}, err
		}
	}
	return Edited{}, fmt.Errorf("%w: others keep changing the document", ErrConflict)
}

// attempt is write on the document as it is now.
func (s *Service) attempt(ctx context.Context, w writing) (Edited, error) {
	d, tree, err := s.read(ctx, w.in.DocumentID)
	if err != nil {
		return Edited{}, err
	}
	swaps, err := tree.Plan(w.edits)
	if err != nil {
		return Edited{}, planError(err)
	}
	if !w.inEffect {
		return s.suggest(ctx, w, d, tree, swaps)
	}
	var note noting
	if w.kept {
		note = func(ctx context.Context, tx Store, c Commit, places []Range, text jsontext.Value) error {
			return s.keepEdit(ctx, tx, w.edit(d, c.Version, places, text), c.At)
		}
	}
	c, err := s.swap(ctx, w.by, d, tree, swaps, NewCommit{Ref: w.in.Ref, Cause: w.in.Run.Cause}, w.limits, note, d.event(EditsMoved))
	if err != nil {
		return Edited{}, err
	}
	out := Edited{InEffect: true}
	if w.kept && c.Version > 0 {
		out.EditID = w.in.Ref
	}
	out.Document, err = s.store.Document(ctx, d.ID)
	return out, err
}

func (w writing) edit(d Document, version int, places []Range, text jsontext.Value) Edit {
	return Edit{
		ID: w.in.Ref, DocumentID: d.ID, ChannelID: d.ChannelID, Suggested: !w.inEffect, By: w.by, For: w.in.Run.For, RunID: w.in.Run.ID,
		Cause: w.in.Run.Cause, Foreign: w.foreign, Version: version, Places: places, Text: text,
	}
}

// keepEdit stores an edit in effect and lets the oldest go.
func (s *Service) keepEdit(ctx context.Context, tx Store, e Edit, at time.Time) error {
	e.At = at
	if err := tx.InsertEdit(ctx, e); err != nil {
		return err
	}
	return tx.TrimEdits(ctx, e.DocumentID, maxEdits, maxEditBytes)
}

// suggest keeps w for a person to decide, once it would fit in the
// document as it is.
func (s *Service) suggest(ctx context.Context, w writing, d Document, tree engine.Doc, swaps []engine.Swap) (Edited, error) {
	fits, err := s.fits(ctx, w.by, tree, swaps, w.limits)
	if err != nil {
		return Edited{}, err
	}
	if !fits {
		return Edited{Document: d, InEffect: true}, nil
	}
	out := Edited{Document: d, EditID: w.in.Ref, Foreign: w.foreign}
	places, text, err := stored(swaps)
	if err != nil {
		return Edited{}, err
	}
	e := w.edit(d, d.Version, places, text)
	e.At = s.now()
	return out, s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		// One at a time, so that they stop at the most there may be.
		if err := tx.Lock(ctx, d.ID); err != nil {
			return err
		}
		n, bytes, err := tx.SuggestedIn(ctx, d.ID)
		if err != nil {
			return err
		}
		if n >= MaxSuggestions || bytes >= maxEditBytes {
			return fmt.Errorf("%w: %d suggestions wait in the document, the most it takes; a person decides them first", ErrConflict, n)
		}
		if err := tx.InsertEdit(ctx, e); err != nil {
			return err
		}
		return emit(ctx, tx, decisionEvents(d))
	})
}

// fits refuses swaps the document could not hold, and says whether they
// change it at all.
func (s *Service) fits(ctx context.Context, by uuid.UUID, tree engine.Doc, swaps []engine.Swap, l Limits) (bool, error) {
	start := time.Now()
	steps, _, err := tree.Swapped(swaps)
	if err != nil || steps == nil {
		return false, planError(err)
	}
	_, _, err = tree.Commit(ctx, nil, steps, s.engineLimits(l))
	if limited := s.charge(ctx, by, start, len(steps)); limited != nil {
		return false, limited
	}
	return err == nil, commitError(err)
}

// known answers an edit sent before.
func (s *Service) known(ctx context.Context, by uuid.UUID, d Document, ref uuid.UUID) (Edited, bool, error) {
	e, err := s.store.Edit(ctx, ref)
	if err == nil {
		if e.By != by || e.DocumentID != d.ID {
			return Edited{}, true, fmt.Errorf("%w: the id is another edit's", ErrConflict)
		}
		return Edited{Document: d, EditID: e.ID, InEffect: !e.Suggested && !e.Rejected, Rejected: e.Rejected, Foreign: e.Foreign}, true, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Edited{}, false, err
	}
	c, err := s.store.CommitByRef(ctx, d.ID, ref)
	switch {
	case errors.Is(err, ErrNotFound):
		return Edited{}, false, nil
	case err != nil:
		return Edited{}, false, err
	case c.By != by:
		return Edited{}, true, fmt.Errorf("%w: the id is another commit's", ErrConflict)
	}
	return Edited{Document: d, InEffect: true}, true, nil
}

// written reads the Markdown of edits, held to the size of a commit. It
// takes a commit of the sender's minute, and others for its time.
func (s *Service) written(ctx context.Context, by uuid.UUID, in []BlockEdit, l Limits) ([]engine.Edit, error) {
	if err := s.count(ctx, by, 1); err != nil {
		return nil, err
	}
	size := 0
	for _, e := range in {
		size += len(e.Markdown)
	}
	if size > l.CommitBytes {
		return nil, fmt.Errorf("%w: markdown: %d bytes at most in one edit", ErrInvalidInput, l.CommitBytes)
	}
	start, out := time.Now(), make([]engine.Edit, len(in))
	var refused error
	for i, e := range in {
		doc, err := engine.Written(e.Markdown, s.live.params)
		if err != nil {
			refused = commitError(err)
			break
		}
		out[i] = engine.Edit{Op: e.Op, Block: e.Block, New: doc}
	}
	if err := s.charge(ctx, by, start, 0); err != nil {
		return nil, err
	}
	return out, refused
}

// planError is what the engine says of an edit, for the caller.
func planError(err error) error {
	if errors.Is(err, engine.ErrRefused) {
		return commitError(err)
	}
	if changed, ok := errors.AsType[*engine.ErrChanged](err); ok {
		return fmt.Errorf("%w: %s", ErrChanged, strings.Join(changed.Blocks, ", "))
	}
	return err
}

// recordEdit puts an edit of automation on record, never its text.
func (s *Service) recordEdit(ctx context.Context, p identity.Principal, channelID uuid.UUID, w writing, out Edited) {
	action := audit.DocumentEditSuggested
	if out.InEffect {
		action = audit.DocumentEditApplied
	}
	details := map[string]string{"documentId": out.Document.ID.String(), "blocks": strconv.Itoa(len(w.edits))}
	for name, id := range map[string]uuid.UUID{
		"editId": out.EditID, "run": w.in.Run.ID, "for": w.in.Run.For, "workflow": w.in.Run.Cause.WorkflowID,
	} {
		if id != (uuid.UUID{}) {
			details[name] = id.String()
		}
	}
	s.record(ctx, p, action, chat.ChannelTarget(channelID), details)
}
