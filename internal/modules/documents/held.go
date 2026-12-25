// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"iter"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

// Records is chat's answer on what legal holds keep
// (docs/explanation/legal-holds.md) and its removal of a thread for good;
// chat's records.Service is one. The holds in force are asked under
// chat.HoldsLock (Store.LockHolds), after the document is locked.
type Records interface {
	// HeldScope is the conversations and people the holds name.
	HeldScope(ctx context.Context) (records.HeldScope, error)
	// HeldThreads lists which of the messages roots a hold covers, or a
	// reply in their thread.
	HeldThreads(ctx context.Context, roots []uuid.UUID) ([]uuid.UUID, error)
	// ScopeOf and HeldThreadsBy are the same of one hold, for its export.
	ScopeOf(ctx context.Context, hold chat.Hold) (records.HeldScope, error)
	HeldThreadsBy(ctx context.Context, hold chat.Hold, roots []uuid.UUID) ([]uuid.UUID, error)
	// LockThread keeps replies out of a message's thread until the caller's
	// transaction ends; false when a hold covers a message of it.
	LockThread(ctx context.Context, root uuid.UUID) (bool, error)
	// RemoveThread deletes a message with its thread for good; false when a
	// hold keeps it.
	RemoveThread(ctx context.Context, root uuid.UUID) (bool, error)
}

// WithRecords sets what answers for the legal holds; without it nothing is
// removed.
func WithRecords(r Records) Option { return func(s *Service) { s.records = r } }

// errNoRecords is a removal without chat's answer on holds: it does nothing
// rather than lose what a hold may keep.
var errNoRecords = errors.New("documents: no answer on legal holds (WithRecords)")

// ErrKept refuses deleting a document a legal hold covers. Its words name
// no hold: who deletes a document need not learn of one.
var ErrKept = fmt.Errorf("%w: the document has to be kept for now", ErrConflict)

// held are the ids of those of ds a hold in force keeps with every version
// and commit: the hold names the conversation, a custodian created the
// document or wrote in it, or the hold covers a message of its thread. It
// ignores the holds' time bounds, so it keeps more rather than less. The
// caller locked ds in tx; held takes the holds' lock.
func (s *Service) held(ctx context.Context, tx Store, ds ...Document) ([]uuid.UUID, error) {
	if s.records == nil {
		return nil, errNoRecords
	}
	if err := tx.LockHolds(ctx); err != nil {
		return nil, err
	}
	scope, err := s.records.HeldScope(ctx)
	if err != nil || len(scope.Channels) == 0 && len(scope.Custodians) == 0 {
		return nil, err
	}
	threads, err := s.records.HeldThreads(ctx, messagesOf(ds))
	if err != nil {
		return nil, err
	}
	return covered(ctx, tx, ds, scope, threads)
}

func messagesOf(ds []Document) []uuid.UUID {
	out := make([]uuid.UUID, len(ds))
	for i, d := range ds {
		out[i] = d.MessageID
	}
	return out
}

// covered are the ids of those of ds that scope covers or whose message is
// one of threads.
func covered(ctx context.Context, store Store, ds []Document, scope records.HeldScope, threads []uuid.UUID) ([]uuid.UUID, error) {
	var out, rest []uuid.UUID
	for _, d := range ds {
		if slices.Contains(scope.Channels, d.ChannelID) || slices.Contains(threads, d.MessageID) {
			out = append(out, d.ID)
		} else {
			rest = append(rest, d.ID)
		}
	}
	if len(rest) == 0 || len(scope.Custodians) == 0 {
		return out, nil
	}
	wrote, err := store.Naming(ctx, scope.Custodians, rest)
	return append(out, wrote...), err
}

// HeldConversations lists the conversations with a document hold covers by
// itself; chat names those it covers a message of. Like HeldLines it
// checks no caller; the holds module does.
func (s *Service) HeldConversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error) {
	if s.records == nil {
		return nil, errNoRecords
	}
	scope, err := s.records.ScopeOf(ctx, hold)
	if err != nil {
		return nil, err
	}
	return s.store.HeldChannels(ctx, scope.Channels, scope.Custodians, hold.From, hold.To)
}

// HeldLine is one line of a conversation's documents in a hold's export:
// a document as it is, a version kept of it, a commit or an edit of
// automation, or what a device sealed for one of an end-to-end encrypted
// conversation.
type HeldLine struct {
	Document *HeldDocument
	Version  *HeldText
	Commit   *Commit
	Sealed   *Entry
	Edit     *HeldEdit
}

// HeldEdit is an edit of automation with what it took away and put there,
// or would, as Markdown, also one rejected or removed while a hold covered
// it.
type HeldEdit struct {
	Edit
	Changes []ChangeView
}

// HeldDocument is a document as it is with the comments on its words; a
// sealed one has no text the server reads.
type HeldDocument struct {
	Document
	HeldText
	Comments []Comment
}

// HeldText is a text with who wrote it since the version before. Markdown
// is empty where a later release wrote the text.
type HeldText struct {
	Version
	Schema   int
	Tree     jsontext.Value
	Markdown string
}

// HeldAfter is a line HeldLines goes on after: a document, or its version,
// commit or edit, or, by Version and Sealed, sealed entry when one is set.
// The zero value is the start.
type HeldAfter struct {
	Document        uuid.UUID
	Version, Commit int
	// Sealed is the entry's ref.
	Sealed uuid.UUID
	Edit   uuid.UUID
}

// HeldLines goes through the documents of a conversation hold covers, each
// with its versions, the newest first, then the commits still kept and
// automation's edits, or with what was sealed for it, in the server's order,
// one at a time: together they may be larger than the memory.
func (s *Service) HeldLines(ctx context.Context, hold chat.Hold, channelID uuid.UUID, after HeldAfter) iter.Seq2[HeldLine, error] {
	return func(yield func(HeldLine, error) bool) {
		// The rest of a document begun, which hold covered then.
		if after.Document != (uuid.UUID{}) && !s.historyOf(ctx, after, yield) {
			return
		}
		documents := pages(exportPage, func(last Document) ([]Document, error) {
			return s.store.Of(ctx, channelID, cmp.Or(last.ID, after.Document), exportPage)
		})
		for d, err := range documents {
			covers := false
			if err == nil {
				covers, err = s.covers(ctx, hold, d)
			}
			if err != nil {
				yield(HeldLine{}, err)
				return
			}
			if covers && !s.linesOf(ctx, d.ID, yield) {
				return
			}
		}
	}
}

// covers reports whether one hold covers d: by a message of its thread
// always, by its conversation or people when it lived in the hold's time.
func (s *Service) covers(ctx context.Context, hold chat.Hold, d Document) (bool, error) {
	if s.records == nil {
		return false, errNoRecords
	}
	threads, err := s.records.HeldThreadsBy(ctx, hold, []uuid.UUID{d.MessageID})
	if err != nil || len(threads) > 0 {
		return len(threads) > 0, err
	}
	edited, err := s.store.LastEdit(ctx, d.ID)
	if err != nil || !overlaps(d, edited, hold.From, hold.To) {
		return false, err
	}
	scope, err := s.records.ScopeOf(ctx, hold)
	if err != nil {
		return false, err
	}
	ids, err := covered(ctx, s.store, []Document{d}, scope, nil)
	return len(ids) > 0, err
}

// overlaps reports whether d was created before to and changed since from,
// or automation last edited it since, also by a suggestion, which changes no
// text; zero for no bound.
func overlaps(d Document, edited, from, to time.Time) bool {
	return (from.IsZero() || !d.UpdatedAt.Before(from) || !edited.Before(from)) && (to.IsZero() || d.CreatedAt.Before(to))
}

// linesOf yields one document's lines; false once yield is done or failed.
// A document or version that went meanwhile is left out.
func (s *Service) linesOf(ctx context.Context, id uuid.UUID, yield func(HeldLine, error) bool) bool {
	d, err := s.heldDocument(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return true
	}
	if !yield(HeldLine{Document: d}, err) || err != nil {
		return false
	}
	return s.historyOf(ctx, HeldAfter{Document: id}, yield)
}

// historyOf yields what follows a document's own line, behind after.
func (s *Service) historyOf(ctx context.Context, after HeldAfter, yield func(HeldLine, error) bool) bool {
	if after.Edit != (uuid.UUID{}) {
		return s.editsOf(ctx, after, yield)
	}
	if after.Commit == 0 {
		for v, err := range s.versionsOf(ctx, after.Document, after.Version) {
			if !yield(HeldLine{Version: &v}, err) || err != nil {
				return false
			}
		}
	}
	for c, err := range s.commitsOf(ctx, after.Document, after.Commit) {
		if !yield(HeldLine{Commit: &c}, err) || err != nil {
			return false
		}
	}
	last := Entry{Version: after.Version, Ref: after.Sealed}
	for e, err := range pages(sealedPage, func(behind Entry) ([]Entry, error) {
		if behind == (Entry{}) {
			behind = last
		}
		return s.store.SealedHistory(ctx, after.Document, behind, sealedPage)
	}) {
		if !yield(HeldLine{Sealed: &e}, err) || err != nil {
			return false
		}
	}
	return s.editsOf(ctx, after, yield)
}

// editsOf yields a document's edits of automation, behind after.
func (s *Service) editsOf(ctx context.Context, after HeldAfter, yield func(HeldLine, error) bool) bool {
	edits := pages(exportPage, func(last Edit) ([]Edit, error) {
		return s.store.EditsAfter(ctx, after.Document, cmp.Or(last.ID, after.Edit), exportPage)
	})
	for e, err := range edits {
		held := HeldEdit{Edit: e}
		if err == nil {
			held.Changes, err = s.changesOf(e)
		}
		if !yield(HeldLine{Edit: &held}, err) || err != nil {
			return false
		}
	}
	return true
}

// changesOf is what an edit changes as it is stored, which for one that
// waits is the text it was made on.
func (s *Service) changesOf(e Edit) ([]ChangeView, error) {
	swaps, err := engine.ReadSwaps(e.Text, e.Places)
	if err != nil {
		return nil, err
	}
	out := make([]ChangeView, len(swaps))
	for i, w := range swaps {
		out[i] = ChangeView{Range: w.At, Before: s.Markdown(w.Old), After: s.Markdown(w.New)}
	}
	return out, nil
}

func (s *Service) heldDocument(ctx context.Context, id uuid.UUID) (*HeldDocument, error) {
	d, state, err := s.store.State(ctx, id)
	if err != nil {
		return nil, err
	}
	sealed, err := s.store.Sealings(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	if at, ok := sealed[id]; ok {
		d.Sealed = &at
		return &HeldDocument{Document: d}, nil
	}
	comments, err := s.store.Comments(ctx, id)
	now := s.heldText(Version{DocumentID: id, Version: d.Version, At: d.UpdatedAt}, state)
	return &HeldDocument{Document: d, HeldText: now, Comments: comments}, err
}

func (s *Service) heldText(v Version, state State) HeldText {
	out := HeldText{Version: v, Schema: state.Schema, Tree: state.Tree}
	if tree, err := engine.Read(state.Tree); err == nil && state.Schema <= SchemaVersion {
		out.Markdown = s.Markdown(tree)
	}
	return out
}

// versionsOf goes through a document's versions, the newest first, before
// one or, for 0, all.
func (s *Service) versionsOf(ctx context.Context, id uuid.UUID, before int) iter.Seq2[HeldText, error] {
	return func(yield func(HeldText, error) bool) {
		for {
			page, err := s.store.Versions(ctx, id, before, exportPage)
			if err != nil {
				yield(HeldText{}, err)
				return
			}
			for _, v := range page {
				_, state, err := s.store.VersionState(ctx, id, v.Version)
				if errors.Is(err, ErrNotFound) {
					continue
				}
				if !yield(s.heldText(v, state), err) || err != nil {
					return
				}
			}
			if len(page) < exportPage {
				return
			}
			before = page[len(page)-1].Version
		}
	}
}

// commitsOf goes through the commits still kept of a document, in order,
// after one or, for 0, all.
func (s *Service) commitsOf(ctx context.Context, id uuid.UUID, after int) iter.Seq2[Commit, error] {
	return func(yield func(Commit, error) bool) {
		if after == 0 {
			first, err := s.store.FirstCommit(ctx, id)
			if err != nil {
				yield(Commit{}, err)
				return
			}
			after = max(first-1, 0)
		}
		for {
			page, err := s.store.Commits(ctx, id, after, exportPage, commitsBytes)
			if err != nil {
				yield(Commit{}, err)
				return
			}
			for _, c := range page {
				if !yield(c, nil) {
					return
				}
			}
			if len(page) == 0 {
				return
			}
			after = page[len(page)-1].Version
		}
	}
}
