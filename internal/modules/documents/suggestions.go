// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/deciding"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

// EditView is an edit of automation as a reader sees it, at the document's
// version.
type EditView struct {
	Edit
	// Changes are what a suggestion would do.
	Changes []ChangeView
	// Written are the blocks of an edit in effect that still read as it
	// wrote them: they carry its mark.
	Written []Range
	// Digest says what Changes show: Accept takes it back, so that nobody
	// accepts what they did not see. "" when a block of it is gone.
	Digest string
}

// Suggested is a suggestion that waits, with the document it is of.
type Suggested struct {
	EditView
	Document Document
}

// ChangeView is one change of a suggestion: the blocks in Range, "" when it
// only inserts, become After, "" when it deletes them. Gone is one whose
// blocks are no longer there.
type ChangeView struct {
	Range         Range
	Before, After string
	Gone          bool
}

// Edits are the suggestions that wait in a document and automation's edits
// in effect, the oldest first, at the version it answers, for a caller who
// reads its conversation.
func (s *Service) Edits(ctx context.Context, id uuid.UUID) (int, []EditView, error) {
	d, views, err := s.views(ctx, id)
	return d.Version, views, err
}

func (s *Service) views(ctx context.Context, id uuid.UUID) (Document, []EditView, error) {
	if _, _, err := s.readable(ctx, id); err != nil {
		return Document{}, nil, err
	}
	// Before the document: an edit read after it may stand at a later version.
	all, err := s.store.Edits(ctx, id)
	if err != nil {
		return Document{}, nil, err
	}
	d, tree, err := s.read(ctx, id)
	if err != nil {
		return Document{}, nil, err
	}
	if all, err = movedEdits(ctx, s.store, d, all); err != nil {
		return Document{}, nil, err
	}
	out := make([]EditView, 0, len(all))
	for _, e := range all {
		v, shows, err := s.viewed(tree, e)
		if err != nil {
			return Document{}, nil, err
		}
		if shows {
			out = append(out, v)
		}
	}
	return d, out, nil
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
			c.Before = s.Markdown(now[0].Old)
		}
		v.Changes = append(v.Changes, c)
	}
	if !slices.ContainsFunc(v.Changes, func(c ChangeView) bool { return c.Gone }) {
		v.Digest, err = engine.Digest(swaps)
	}
	return v, true, err
}

// wrote reports whether swaps wrote a block, not only deleted some.
func wrote(swaps []engine.Swap) bool {
	return slices.ContainsFunc(swaps, func(w engine.Swap) bool { return !w.New.None() })
}

// Waiting lists up to limit suggestions that wait for the caller, a person
// who may post in their conversations, the oldest first behind after, in
// after.ChannelID when it is not zero. Anyone else lists none.
func (s *Service) Waiting(ctx context.Context, after deciding.Key, limit int) ([]Suggested, error) {
	p, err := s.person(ctx)
	if errors.Is(err, ErrForbidden) {
		return nil, nil
	}
	if err != nil || !p.Allows(identity.ScopeChannelDocumentsRead) {
		return nil, err
	}
	edits, err := deciding.Waiting(ctx, s.chat, p, after, limit, s.store.Suggestions,
		func(e Edit) deciding.Key { return deciding.Key{ChannelID: e.ChannelID, At: e.At, ID: e.ID} })
	if err != nil {
		return nil, err
	}
	// A document is read once, however many wait in it.
	read := map[uuid.UUID][]Suggested{}
	out := make([]Suggested, 0, len(edits))
	for _, e := range edits {
		if _, ok := read[e.DocumentID]; !ok {
			d, views, err := s.views(ctx, e.DocumentID)
			if err != nil && !errors.Is(err, ErrNotFound) && !chat.Unreadable(err) {
				return nil, err
			}
			of := make([]Suggested, len(views))
			for i, v := range views {
				of[i] = Suggested{EditView: v, Document: d}
			}
			read[e.DocumentID] = of
		}
		// One decided by now is left out.
		if i := slices.IndexFunc(read[e.DocumentID], func(s Suggested) bool { return s.ID == e.ID && s.EditView.Suggested }); i >= 0 {
			out = append(out, read[e.DocumentID][i])
		}
	}
	return out, nil
}

// person is the caller, who must be one: automation decides nothing.
func (s *Service) person(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	automation, err := s.automation(ctx, p.UserID)
	if err != nil {
		return identity.Principal{}, err
	}
	if automation {
		return identity.Principal{}, fmt.Errorf("%w: a person decides about what automation writes", ErrForbidden)
	}
	return p, nil
}

// Suggestion is one the caller decides, with the document it is of;
// ErrNotFound for any other edit and for who may not write there.
func (s *Service) Suggestion(ctx context.Context, id uuid.UUID) (EditView, Document, error) {
	p, err := s.person(ctx)
	if err != nil {
		if errors.Is(err, ErrForbidden) {
			err = ErrNotFound
		}
		return EditView{}, Document{}, err
	}
	e, err := s.store.Edit(ctx, id)
	if err != nil {
		return EditView{}, Document{}, err
	}
	if !e.Suggested || !p.Allows(identity.ScopeChannelDocumentsRead) || !p.Reaches(e.ChannelID) {
		return EditView{}, Document{}, ErrNotFound
	}
	if _, err := s.editable(ctx, e.DocumentID); err != nil {
		if errors.Is(err, chat.ErrForbidden) || chat.Unreadable(err) {
			err = ErrNotFound
		}
		return EditView{}, Document{}, err
	}
	e, d, tree, err := s.standing(ctx, e)
	if err != nil {
		return EditView{}, Document{}, err
	}
	v, _, err := s.viewed(tree, e)
	return v, d, err
}

// standing is e where it stands in the document's text now.
func (s *Service) standing(ctx context.Context, e Edit) (Edit, Document, engine.Doc, error) {
	d, tree, err := s.read(ctx, e.DocumentID)
	if err != nil {
		return Edit{}, Document{}, engine.Doc{}, err
	}
	now, err := movedEdits(ctx, s.store, d, []Edit{e})
	if err != nil {
		return Edit{}, Document{}, engine.Doc{}, err
	}
	return now[0], d, tree, nil
}

// deciding is a suggestion the caller, whose key writes documents, decides.
func (s *Service) deciding(ctx context.Context, id uuid.UUID) (identity.Principal, EditView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, EditView{}, err
	}
	if _, err := p.Doing(identity.ScopeChannelDocumentsWrite); err != nil {
		return identity.Principal{}, EditView{}, err
	}
	e, _, err := s.Suggestion(ctx, id)
	if err != nil {
		return identity.Principal{}, EditView{}, err
	}
	return p, e, s.count(ctx, p.UserID, 1)
}

// Accept puts a suggestion in effect as it stands now: a commit of who
// suggested it, which names the caller as who accepted it. digest is what
// they saw (EditView.Digest). ErrChanged names the blocks that read
// otherwise by now or are gone.
func (s *Service) Accept(ctx context.Context, id uuid.UUID, digest string) (Document, error) {
	if digest == "" {
		return Document{}, fmt.Errorf("%w: digest: what the suggestion showed when it was accepted", ErrInvalidInput)
	}
	p, e, err := s.deciding(ctx, id)
	if err != nil {
		return Document{}, err
	}
	d, err := s.again(ctx, e.Edit, func(ctx context.Context, e Edit, d Document, tree engine.Doc, l Limits) error {
		swaps, err := engine.ReadSwaps(e.Text, e.Places)
		if err != nil {
			return err
		}
		if swaps, err = tree.Shown(swaps, digest); err != nil {
			return planError(err)
		}
		c, err := s.swap(ctx, e.By, d, tree, swaps, NewCommit{Ref: e.ID, Cause: e.Cause}, l,
			func(ctx context.Context, tx Store, c Commit, places []Range, text jsontext.Value) error {
				e.Suggested, e.AcceptedBy, e.Version, e.Places, e.Text = false, p.UserID, c.Version, places, text
				if err := tx.AcceptEdit(ctx, e); err != nil {
					return err
				}
				return tx.TrimEdits(ctx, e.DocumentID, maxEdits, maxEditBytes)
			}, decisionEvents(d)...)
		if err == nil && c.Version == 0 { // it reads so already
			return s.drop(ctx, d, e.ID)
		}
		return err
	})
	if err == nil {
		s.recordDecision(ctx, p, audit.DocumentEditAccepted, e.Edit)
	}
	return d, err
}

// Reject removes a suggestion; the same edit sent again stays rejected.
func (s *Service) Reject(ctx context.Context, id uuid.UUID) error {
	p, e, err := s.deciding(ctx, id)
	if err != nil {
		return err
	}
	d, err := s.store.Document(ctx, e.DocumentID)
	if err != nil {
		return err
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.Lock(ctx, d.ID); err != nil {
			return err
		}
		if err := tx.RejectEdit(ctx, id); err != nil {
			return err
		}
		if err := tx.TrimEdits(ctx, d.ID, maxEdits, maxEditBytes); err != nil {
			return err
		}
		return emit(ctx, tx, decisionEvents(d))
	})
	if err != nil {
		return err
	}
	s.recordDecision(ctx, p, audit.DocumentEditRejected, e.Edit)
	return nil
}

// drop removes an edit that nothing is left of.
func (s *Service) drop(ctx context.Context, d Document, id uuid.UUID) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.Lock(ctx, d.ID); err != nil {
			return err
		}
		if err := deleted(ctx, tx, id); err != nil {
			return err
		}
		return emit(ctx, tx, decisionEvents(d))
	})
}

// deleted removes an edit, once: of two who do it one finds it gone.
func deleted(ctx context.Context, tx Store, id uuid.UUID) error {
	n, err := tx.DeleteEdits(ctx, []uuid.UUID{id})
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// Undo puts the blocks an edit of automation changed back as they were, as
// a commit of the caller, a person. ErrChanged names the blocks that
// someone changed since; then nothing is undone.
func (s *Service) Undo(ctx context.Context, documentID, id uuid.UUID) (Document, error) {
	p, err := s.person(ctx)
	if err != nil {
		return Document{}, err
	}
	if _, err := s.editable(ctx, documentID); err != nil {
		return Document{}, err
	}
	if err := s.count(ctx, p.UserID, 1); err != nil {
		return Document{}, err
	}
	e, err := s.store.Edit(ctx, id)
	if err != nil {
		return Document{}, err
	}
	if e.DocumentID != documentID || e.Suggested || e.Rejected {
		return Document{}, ErrNotFound
	}
	d, err := s.again(ctx, e, func(ctx context.Context, e Edit, d Document, tree engine.Doc, l Limits) error {
		swaps, err := engine.ReadSwaps(e.Text, e.Places)
		if err != nil {
			return err
		}
		c, err := s.swap(ctx, p.UserID, d, tree, engine.Undo(swaps), NewCommit{Ref: uuid.NewV7()}, l,
			func(ctx context.Context, tx Store, _ Commit, _ []Range, _ jsontext.Value) error {
				return deleted(ctx, tx, id)
			})
		if err == nil && c.Version == 0 {
			return s.drop(ctx, d, id)
		}
		return err
	})
	if err == nil {
		s.recordDecision(ctx, p, audit.DocumentEditUndone, e)
	}
	return d, err
}

// again does to the document what an edit asks for where it stands now,
// also while others write. A commit of it may be as large as it was stored:
// it was held to its size when it was made.
func (s *Service) again(
	ctx context.Context, e Edit, do func(ctx context.Context, e Edit, d Document, tree engine.Doc, l Limits) error,
) (Document, error) {
	pol, err := s.effective(ctx)
	if err != nil {
		return Document{}, err
	}
	l := pol.Limits
	l.CommitBytes = max(l.CommitBytes, mostCommitBytes)
	for range maxTries {
		now, d, tree, err := s.standing(ctx, e)
		if err != nil {
			return Document{}, err
		}
		err = do(ctx, now, d, tree, l)
		if err == nil {
			return s.store.Document(ctx, d.ID)
		}
		if !errors.Is(err, errMoved) {
			return Document{}, err
		}
	}
	return Document{}, fmt.Errorf("%w: others keep changing the document", ErrConflict)
}

func (s *Service) recordDecision(ctx context.Context, p identity.Principal, action audit.Action, e Edit) {
	s.record(ctx, p, action, chat.ChannelTarget(e.ChannelID), map[string]string{
		"documentId": e.DocumentID.String(), "editId": e.ID.String(), "by": e.By.String(),
	})
}
