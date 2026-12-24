// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

const (
	// MaxComments is how many comments a document has at most.
	MaxComments = 500
	// quoteRunes is how much of the words a comment is about it repeats.
	quoteRunes = 200
)

// Range is a part of a document by the editor's positions.
type Range = engine.Range

// Comment is a reply in the thread of a document's message that is about a
// range of the text as it was at Version.
type Comment struct {
	MessageID  uuid.UUID
	DocumentID uuid.UUID
	Version    int
	Range      Range
}

// CommentView is a comment as a reader sees it: Words are what it is about
// now, "" once they were deleted.
type CommentView struct {
	Comment
	Words string
	By    uuid.UUID
	At    time.Time
}

// NewComment is a comment to make: its text and the range at the version
// the caller sees.
type NewComment struct {
	Markdown string
	Version  int
	Range    Range
}

// Comment posts a reply in the document's thread that stays on the words of
// the range. It is a message of the caller's, so their API key needs the
// scope to write messages as well.
func (s *Service) Comment(ctx context.Context, id uuid.UUID, in NewComment) (CommentView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return CommentView{}, err
	}
	poster, err := p.Doing(identity.ScopeChatWrite)
	if err != nil {
		return CommentView{}, err
	}
	if _, err := s.editable(ctx, id); err != nil {
		return CommentView{}, err
	}
	d, tree, err := s.read(ctx, id)
	if err != nil {
		return CommentView{}, err
	}
	since, err := s.since(ctx, d, in.Version)
	if err != nil {
		return CommentView{}, err
	}
	if in.Range.From < 0 || in.Range.Gone() {
		return CommentView{}, fmt.Errorf("%w: from: a comment is about a range of the text", ErrInvalidInput)
	}
	now, err := engine.Moved([]Range{in.Range}, since)
	if err != nil {
		return CommentView{}, err
	}
	out := CommentView{DocumentID: id, Version: d.Version, Range: now[0], Words: quote(tree.Words(now[0]))}
	if out.Words == "" {
		return CommentView{}, fmt.Errorf("%w: from: there are no words in this range of the document", ErrInvalidInput)
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		// The document before its message, as Delete takes them; and one
		// comment at a time, so that they stop at the most there may be.
		if err := tx.Lock(ctx, id); err != nil {
			return err
		}
		if err := s.roomForComment(ctx, tx, id); err != nil {
			return err
		}
		m, err := s.chat.Post(identity.WithPrincipal(ctx, poster), d.ChannelID, chat.NewMessage{Markdown: in.Markdown, ThreadRootID: d.MessageID})
		if err != nil {
			return err
		}
		out.MessageID, out.By, out.At = m.ID, m.AuthorID, m.CreatedAt
		if err := tx.InsertComment(ctx, out.Comment); err != nil {
			return err
		}
		return tx.Emit(ctx, d.event(Commented))
	})
	return out, err
}

// roomForComment is ErrConflict at the most comments; those whose message
// was deleted make room first.
func (s *Service) roomForComment(ctx context.Context, tx Store, id uuid.UUID) error {
	all, err := tx.Comments(ctx, id)
	if err != nil || len(all) < MaxComments {
		return err
	}
	_, gone, err := s.messagesOf(ctx, all)
	if err != nil {
		return err
	}
	if len(gone) == 0 {
		return fmt.Errorf("%w: the document has %d comments, the most it may have", ErrConflict, MaxComments)
	}
	return tx.DeleteComments(ctx, gone)
}

// messagesOf are the comments' messages by id, and the ids of those that
// are gone.
func (s *Service) messagesOf(ctx context.Context, all []Comment) (map[uuid.UUID]chat.MessageView, []uuid.UUID, error) {
	found, gone := map[uuid.UUID]chat.MessageView{}, []uuid.UUID(nil)
	for some := range slices.Chunk(all, chat.MaxMessagesByID) {
		ids := make([]uuid.UUID, len(some))
		for i, c := range some {
			ids[i] = c.MessageID
		}
		views, unavailable, err := s.chat.MessagesByID(ctx, ids)
		if err != nil {
			return nil, nil, err
		}
		gone = append(gone, unavailable...)
		for _, m := range views {
			if m.Deleted() {
				gone = append(gone, m.ID)
				continue
			}
			found[m.ID] = m
		}
	}
	return found, gone, nil
}

// Comments are a document's comments, the oldest first, at the version it
// answers, for a caller who reads its conversation. Deleted ones are left
// out.
func (s *Service) Comments(ctx context.Context, id uuid.UUID) (int, []CommentView, error) {
	if _, _, err := s.readable(ctx, id); err != nil {
		return 0, nil, err
	}
	// Before the document: a comment read after it may stand at a later version.
	all, err := s.store.Comments(ctx, id)
	if err != nil {
		return 0, nil, err
	}
	d, tree, err := s.read(ctx, id)
	if err != nil {
		return 0, nil, err
	}
	all, err = moved(ctx, s.store, d, all)
	if err != nil {
		return 0, nil, err
	}
	messages, _, err := s.messagesOf(ctx, all)
	if err != nil {
		return 0, nil, err
	}
	out := make([]CommentView, 0, len(all))
	for _, c := range all {
		if m, ok := messages[c.MessageID]; ok {
			out = append(out, CommentView{Comment: c, Words: quote(tree.Words(c.Range)), By: m.AuthorID, At: m.CreatedAt})
		}
	}
	return d.Version, out, nil
}

// moved are comments where they stand at d's version. Every version kept
// stores them so (save), which leaves the few commits since to each read. A
// comment whose commits are gone has lost its words.
func moved(ctx context.Context, store Store, d Document, comments []Comment) ([]Comment, error) {
	out := slices.Clone(comments)
	slices.SortStableFunc(out, func(a, b Comment) int { return a.Version - b.Version })
	for n := 0; n < len(out) && out[0].Version < d.Version; {
		// Those at the lowest version go on together with all that they reach.
		at := out[0].Version
		n = 0
		for n < len(out) && out[n].Version == at {
			n++
		}
		until := d.Version
		if n < len(out) {
			until = min(until, out[n].Version)
		}
		commits, err := store.Commits(ctx, d.ID, at, min(until-at, commitPage), commitsBytes)
		if err != nil {
			return nil, err
		}
		if err := move(out[:n], commits, until); err != nil {
			return nil, err
		}
		n = 0
	}
	slices.SortFunc(out, func(a, b Comment) int { return a.MessageID.Compare(b.MessageID) })
	return out, nil
}

// move moves comments of one version over commits, or to until without
// their words when there are none.
func move(comments []Comment, commits []Commit, until int) error {
	ranges, steps := make([]Range, len(comments)), make([]jsontext.Value, len(commits))
	for i, c := range comments {
		ranges[i] = c.Range
	}
	for i, c := range commits {
		steps[i] = c.Steps
	}
	ranges, err := engine.Moved(ranges, steps)
	if err != nil {
		return err
	}
	for i := range comments {
		comments[i].Range = ranges[i]
		if comments[i].Version += len(commits); len(commits) == 0 {
			comments[i].Version, comments[i].Range = until, Range{}
		}
	}
	return nil
}

// quote is the start of words, never with half a mention at its end.
func quote(words string) string {
	if utf8.RuneCountInString(words) <= quoteRunes {
		return words
	}
	start := string([]rune(words)[:quoteRunes])
	if at := strings.LastIndex(start, "<@"); at >= 0 && !strings.Contains(start[at:], ">") {
		start = start[:at]
	}
	return start + "…"
}
