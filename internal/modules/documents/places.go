// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

// place is a range of a document's text at a version: what a comment is
// about, where an edit of automation stands. It is lost once the commits it
// would move over are gone.
type place struct {
	version int
	at      Range
	lost    bool
}

// moved are places, in their order, where they stand at d's version. Every
// version kept stores them so (keep), which leaves the few commits since to
// each read.
func moved(ctx context.Context, store Store, d Document, places []place) ([]place, error) {
	out := slices.Clone(places)
	order := make([]*place, len(out))
	for i := range out {
		order[i] = &out[i]
	}
	slices.SortStableFunc(order, func(a, b *place) int { return a.version - b.version })
	for len(order) > 0 && order[0].version < d.Version {
		// Those at the lowest version go on together with all that they reach.
		at, n := order[0].version, 0
		for n < len(order) && order[n].version == at {
			n++
		}
		until := d.Version
		if n < len(order) {
			until = min(until, order[n].version)
		}
		commits, err := store.Commits(ctx, d.ID, at, min(until-at, commitPage), commitsBytes)
		if err != nil {
			return nil, err
		}
		if err := move(order[:n], commits, until); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// move moves places of one version over commits, or to until as lost when
// there are none.
func move(places []*place, commits []Commit, until int) error {
	ranges, steps := make([]Range, len(places)), make([]jsontext.Value, len(commits))
	for i, p := range places {
		ranges[i] = p.at
	}
	for i, c := range commits {
		steps[i] = c.Steps
	}
	ranges, err := engine.Moved(ranges, steps)
	if err != nil {
		return err
	}
	for i, p := range places {
		p.at = ranges[i]
		if p.version += len(commits); len(commits) == 0 {
			p.version, p.at, p.lost = until, Range{}, true
		}
	}
	return nil
}

// movedComments are comments where they stand at d's version; one whose
// place is lost has lost its words.
func movedComments(ctx context.Context, store Store, d Document, comments []Comment) ([]Comment, error) {
	places := make([]place, len(comments))
	for i, c := range comments {
		places[i] = place{version: c.Version, at: c.Range}
	}
	places, err := moved(ctx, store, d, places)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(comments)
	for i, p := range places {
		out[i].Version, out[i].Range = p.version, p.at
	}
	return out, nil
}

// movedEdits are edits where they stand at d's version; a change whose
// place is lost has none.
func movedEdits(ctx context.Context, store Store, d Document, edits []Edit) ([]Edit, error) {
	var places []place
	for _, e := range edits {
		for _, r := range e.Places {
			places = append(places, place{version: e.Version, at: r})
		}
	}
	places, err := moved(ctx, store, d, places)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(edits)
	for i := range out {
		n := len(out[i].Places)
		out[i].Places = make([]Range, n)
		for j, p := range places[:n] {
			out[i].Places[j] = p.at
			if p.lost {
				out[i].Places[j] = Range{From: -1, To: -1}
			}
		}
		places, out[i].Version = places[n:], max(out[i].Version, d.Version)
	}
	return out, nil
}

// standingEdits are d's edits of automation where they stand in state, and
// the ids of those in effect whose every block someone rewrote: they have
// no mark any more, nothing undoes them and they would keep text nobody
// sees.
func standingEdits(ctx context.Context, store Store, d Document, state State) ([]Edit, []uuid.UUID, error) {
	all, err := store.Edits(ctx, d.ID)
	if err != nil || len(all) == 0 {
		return nil, nil, err
	}
	tree, err := engine.Read(state.Tree)
	if err != nil {
		return nil, nil, err
	}
	if all, err = movedEdits(ctx, store, d, all); err != nil {
		return nil, nil, err
	}
	var gone []uuid.UUID
	for _, e := range all {
		if e.Suggested || e.Version > d.Version {
			continue
		}
		swaps, err := engine.ReadSwaps(e.Text, e.Places)
		if err != nil {
			return nil, nil, err
		}
		if wrote(swaps) && len(tree.Kept(swaps)) == 0 {
			gone = append(gone, e.ID)
		}
	}
	return all, gone, nil
}

// wrote reports whether swaps wrote a block, not only deleted some.
func wrote(swaps []engine.Swap) bool {
	return slices.ContainsFunc(swaps, func(w engine.Swap) bool { return !w.New.None() })
}

// viewed is e as a reader sees it, and whether there is anything to see: an
// edit in effect whose every block someone rewrote has no mark, and its
// undo would be refused. One that only deleted blocks may still be undone.
func (s *Service) viewed(tree engine.Doc, e Edit) (EditView, bool, error) {
	swaps, err := engine.ReadSwaps(e.Text, e.Places)
	if err != nil {
		return EditView{}, false, err
	}
	v := EditView{Edit: e}
	if !e.Suggested {
		v.Written = tree.Kept(swaps)
		return v, len(v.Written) > 0 || !wrote(swaps), nil
	}
	for i, w := range swaps {
		c := ChangeView{Range: w.At, After: s.Markdown(w.New)}
		now, err := tree.Standing([]engine.Swap{w})
		if c.Gone = err != nil; !c.Gone {
			swaps[i] = now[0]
			if c.Before = s.Markdown(now[0].Old); w.At.From == w.At.To {
				c.Below = new(tree.TextAbove(w.At.From, belowRunes))
			}
		}
		v.Changes = append(v.Changes, c)
	}
	if !slices.ContainsFunc(v.Changes, func(c ChangeView) bool { return c.Gone }) {
		v.Digest, err = engine.Digest(swaps)
	}
	return v, true, err
}

// CaretEvery is how often a person's caret in one document is told at
// most.
const CaretEvery = time.Second

// Caret is where a person is in a document: their selection's ends as
// positions in the text at Version; Left when they closed it.
type Caret struct {
	Version      int
	Anchor, Head int
	Left         bool
}

// Show tells the conversation's readers where the caller is in the
// document, as typing is told; whoever may write there is shown.
func (s *Service) Show(ctx context.Context, id uuid.UUID, c Caret) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if c.Version < 0 || c.Anchor < 0 || c.Head < 0 {
		return fmt.Errorf("%w: a caret is at a position of a version", ErrInvalidInput)
	}
	d, err := s.editable(ctx, id)
	if err != nil {
		return err
	}
	event := map[string]any{
		"type": DocumentCaret, "channelId": d.ChannelID.String(), "documentId": id.String(), "userId": p.UserID.String(), "version": c.Version,
	}
	// Leaving is told apart from moving, so the pace of one never drops the
	// other.
	key := "document-left:"
	if !c.Left {
		key = "document-caret:"
		event["anchor"], event["head"] = c.Anchor, c.Head
	}
	payload, err := json.Marshal(event, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return s.chat.Tell(ctx, d.ChannelID, key+id.String(), CaretEvery, payload)
}
