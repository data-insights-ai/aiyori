// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

const (
	// SaveEvery is how often SaveVersions looks for edits that paused.
	SaveEvery = 15 * time.Second
	// pause is how long nobody writes before a version is kept.
	pause = 2 * time.Minute
	// manyCommits keeps one also while people go on writing.
	manyCommits = 200
	// manyBytes keeps one once the steps since the last take as much: whoever
	// reads the comments moves them over these steps.
	manyBytes = commitsBytes
	// savedPerRound bounds one round; the next goes on.
	savedPerRound = 100
)

// Version is a text of a document that is kept, as people see it: Version
// is the document's then, Authors sent what changed since the one before.
type Version struct {
	DocumentID uuid.UUID
	Version    int
	Authors    []uuid.UUID
	At         time.Time
}

// SaveVersions keeps a version of each document whose edits paused or grew
// many, and answers how many it kept. It acts for nobody: a round of the
// module calls it. One document that fails does not hold up the others.
func (s *Service) SaveVersions(ctx context.Context) (int, error) {
	ids, err := s.store.Unsaved(ctx, s.now().Add(-pause), manyCommits, manyBytes, savedPerRound)
	if err != nil {
		return 0, err
	}
	kept := 0
	var errs []error
	for _, id := range ids {
		ok, err := s.save(ctx, id)
		if err != nil && !errors.Is(err, ErrNotFound) {
			errs = append(errs, fmt.Errorf("documents: keep a version of %s: %w", id, err))
		}
		if ok {
			kept++
		}
	}
	return kept, errors.Join(errs...)
}

// save keeps the document as it is now, unless it reads as the version kept
// last or another replica is ahead.
func (s *Service) save(ctx context.Context, id uuid.UUID) (bool, error) {
	kept := false
	err := s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		d, state, err := tx.State(ctx, id)
		if err != nil {
			return err
		}
		events, err := s.keep(ctx, tx, d, state)
		if err != nil {
			return err
		}
		kept = len(events) > 0
		return emit(ctx, tx, events)
	})
	return kept && err == nil, err
}

// keep keeps d with its text as a version in the caller's transaction and
// answers the events of it, which the caller emits last; none when it kept
// nothing.
func (s *Service) keep(ctx context.Context, tx Store, d Document, state State) ([]Event, error) {
	if d.Version == 0 {
		return nil, nil
	}
	// Before MarkSaved locks the document: moving many comments over many
	// commits must not hold up who writes.
	comments, err := tx.Comments(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	if comments, err = movedComments(ctx, tx, d, comments); err != nil {
		return nil, err
	}
	edits, gone, err := standingEdits(ctx, tx, d, state)
	if err != nil {
		return nil, err
	}
	first, err := tx.MarkSaved(ctx, d.ID, d.Version)
	if err != nil || !first {
		return nil, err
	}
	if err := tx.MoveComments(ctx, d.Version, comments); err != nil {
		return nil, err
	}
	if err := tx.MoveEdits(ctx, d.Version, edits); err != nil {
		return nil, err
	}
	if _, err := s.removeEdits(ctx, tx, d, gone); err != nil {
		return nil, err
	}
	after, before, err := latest(ctx, tx, d.ID)
	if err != nil || bytes.Equal(before.Tree, state.Tree) {
		return nil, err
	}
	if err := tx.InsertVersion(ctx, Version{DocumentID: d.ID, Version: d.Version, At: d.UpdatedAt}, state, after); err != nil {
		return nil, err
	}
	if err := s.mention(ctx, tx, d, state, after, before); err != nil {
		return nil, err
	}
	return savedEvents(ctx, tx, d, after)
}

// keepReplaced keeps the text that c, a restore, is about to replace, so
// that it can be found again whoever wrote last.
func (s *Service) keepReplaced(ctx context.Context, tx Store, c Commit) ([]Event, error) {
	d, state, err := tx.State(ctx, c.DocumentID)
	if err != nil {
		return nil, err
	}
	if d.Version != c.Version-1 {
		return nil, errMoved
	}
	return s.keep(ctx, tx, d, state)
}

// latest is the version kept last with its text; none is version 0.
func latest(ctx context.Context, tx Store, id uuid.UUID) (int, State, error) {
	last, err := tx.Versions(ctx, id, 0, 1)
	if err != nil || len(last) == 0 {
		return 0, State{}, err
	}
	_, state, err := tx.VersionState(ctx, id, last[0].Version)
	return last[0].Version, state, err
}

// mention tells those the text mentions now and did not at the version
// before, each by whoever wrote the mention; chat holds to what they
// may. Where they may not post any more, or nobody may, it tells nobody.
func (s *Service) mention(ctx context.Context, tx Store, d Document, state State, after int, before State) error {
	tree, err := engine.Read(state.Tree)
	if err != nil {
		return err
	}
	var had []string
	if after > 0 {
		old, err := engine.Read(before.Tree)
		if err != nil {
			return err
		}
		had = old.Mentions()
	}
	added := slices.DeleteFunc(tree.Mentions(), func(id string) bool { return slices.Contains(had, id) })
	added = added[:min(len(added), mentions.MaxMentions)]
	tokens, authors := map[uuid.UUID]string{}, []uuid.UUID(nil)
	for _, id := range added {
		by, err := tx.Wrote(ctx, d.ID, after, engine.WrittenAs(id))
		if err != nil {
			return err
		}
		if by == (uuid.UUID{}) {
			continue
		}
		if tokens[by] == "" {
			authors = append(authors, by)
		}
		tokens[by] += "<@" + id + "> "
	}
	for _, by := range authors {
		err := s.chat.MentionWithin(ctx, d.MessageID, by, tokens[by])
		if err != nil && !chat.Unreadable(err) && !errors.Is(err, chat.ErrConflict) && !errors.Is(err, chat.ErrEncrypted) {
			return err
		}
	}
	return nil
}

// Versions pages through a document's versions, the newest first, for a
// caller who reads its conversation. A sealed one's are its snapshots.
func (s *Service) Versions(ctx context.Context, id uuid.UUID, before, limit int) ([]Version, bool, error) {
	_, c, err := s.readable(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if c.Encrypted {
		return s.snapshots(ctx, id, before, limit)
	}
	limit = paging.Limit(limit)
	items, err := s.store.Versions(ctx, id, before, limit+1)
	if err != nil || len(items) <= limit {
		return items, false, err
	}
	return items[:limit], true, nil
}

// VersionText is a version with its text.
type VersionText struct {
	Version
	Tree engine.Doc
}

// VersionOf is one version with its text, for a caller who reads the
// conversation.
func (s *Service) VersionOf(ctx context.Context, id uuid.UUID, version int) (VersionText, error) {
	if _, _, err := s.readable(ctx, id); err != nil {
		return VersionText{}, err
	}
	return s.version(ctx, id, version)
}

func (s *Service) version(ctx context.Context, id uuid.UUID, version int) (VersionText, error) {
	v, state, err := s.store.VersionState(ctx, id, version)
	if err != nil {
		return VersionText{}, err
	}
	if state.Schema > SchemaVersion {
		return VersionText{}, ErrNewer
	}
	tree, err := engine.Read(state.Tree)
	return VersionText{Version: v, Tree: tree}, err
}

// Restore writes a version's text as a commit of the caller, so that what
// was there before stays in the history and everyone who has the document
// open sees it come in. Restoring what the document reads already changes
// nothing.
func (s *Service) Restore(ctx context.Context, id uuid.UUID, version int) (Document, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Document{}, err
	}
	if _, err := s.editable(ctx, id); err != nil {
		return Document{}, err
	}
	if err := s.byHand(ctx, p.UserID); err != nil {
		return Document{}, err
	}
	if err := s.count(ctx, p.UserID, 1); err != nil {
		return Document{}, err
	}
	old, err := s.version(ctx, id, version)
	if err != nil {
		return Document{}, err
	}
	d, tree, err := s.read(ctx, id)
	if err != nil {
		return Document{}, err
	}
	steps, err := tree.Replaced(old.Tree)
	if err != nil || steps == nil {
		return d, err
	}
	if err := s.countRestore(ctx, p.UserID, tree, len(steps)); err != nil {
		return Document{}, err
	}
	return s.replace(ctx, p.UserID, id, old.Tree)
}

// replace makes to the document's text as a commit of by, also when others
// write meanwhile; the text it replaces is kept with it.
func (s *Service) replace(ctx context.Context, by, id uuid.UUID, to engine.Doc) (Document, error) {
	pol, err := s.effective(ctx)
	if err != nil {
		return Document{}, err
	}
	for range maxTries {
		d, tree, err := s.read(ctx, id)
		if err != nil {
			return Document{}, err
		}
		steps, err := tree.Replaced(to)
		if err != nil || steps == nil {
			return d, err
		}
		l := pol.Limits
		l.CommitBytes = max(l.CommitBytes, len(steps)) // one step, whatever its size
		_, err = s.try(ctx, by, id, NewCommit{Version: d.Version, Ref: uuid.NewV7(), Schema: SchemaVersion, Steps: steps}, l, s.keepReplaced)
		if err == nil {
			return s.store.Document(ctx, id)
		}
		if !errors.Is(err, errMoved) {
			return Document{}, err
		}
	}
	return Document{}, fmt.Errorf("%w: others keep changing the document", chat.ErrConflict)
}

// countRestore takes from the person's minute what a restore stores: the
// text it keeps first and the step that replaces it, by their whole size,
// which is not held to a commit's bound. Half a minute's commits at most,
// so the largest document can still be restored.
func (s *Service) countRestore(ctx context.Context, person uuid.UUID, now engine.Doc, step int) error {
	raw, err := now.JSON()
	if err != nil {
		return err
	}
	return s.count(ctx, person, min(CommitsPerMinute/2, (len(raw)+step)/commitWeight))
}

// Cause is the workflow run a commit came from: its own step, or an
// assistant answering for it. The zero Cause is a person, or an assistant
// no workflow asked.
type Cause struct {
	WorkflowID uuid.UUID
	RunDepth   int
}

// Causes is where a kept version came from, for the workflows that hear
// of it (docs/explanation/workflows.md, "Loops").
type Causes struct {
	// RunDepth is the highest depth of the runs with a commit in it; nil
	// when no run has one.
	RunDepth *int
	// WorkflowID is the workflow every commit came from; zero when people
	// or several workflows wrote.
	WorkflowID uuid.UUID
}

// causesOf sums up the distinct causes of a version's commits.
func causesOf(all []Cause) Causes {
	var out Causes
	for i, c := range all {
		if c.WorkflowID != (uuid.UUID{}) && (out.RunDepth == nil || c.RunDepth > *out.RunDepth) {
			out.RunDepth = new(c.RunDepth)
		}
		switch {
		case i == 0:
			out.WorkflowID = c.WorkflowID
		case c.WorkflowID != out.WorkflowID:
			out.WorkflowID = uuid.UUID{}
		}
	}
	return out
}

// savedEvents tell screens and modules of d's version just kept, the one
// before it being after.
func savedEvents(ctx context.Context, tx Store, d Document, after int) ([]Event, error) {
	causes, err := tx.Causes(ctx, d.ID, after, d.Version)
	if err != nil {
		return nil, err
	}
	saved := d.event(Saved)
	saved.Causes = new(causesOf(causes))
	return []Event{d.event(Saved), saved}, nil
}
