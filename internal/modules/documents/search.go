// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

const (
	// IndexEvery is how often IndexTexts looks for changed documents.
	IndexEvery = 15 * time.Second
	// indexedPerRound bounds one round; the next goes on.
	indexedPerRound = 100
	// A search looks at the text of at most maxBehind documents the index is
	// behind of, the best by it. It searches a tree of up to maxBehindBytes
	// anew; of a larger one, whose words cost too much, the place alone.
	maxBehind      = 3
	maxBehindBytes = 128 << 10
)

// Found is what the store looks for: documents of ChannelIDs changed in
// [Since, Until) with every one of Phrases in the index, or with Any of
// them; the newest change first, or ByRank those with the most of the
// phrases first, then those that have their words most often. Only those
// are found whose index is current, or, with Behind, only those whose index
// is of an earlier state: what it says may be gone from the text.
type Found struct {
	Phrases      [][]string
	Any, ByRank  bool
	Behind       bool
	ChannelIDs   []uuid.UUID
	Since, Until time.Time
	Limit        int
}

// Hit is a document the store found, what of it matched and the size of
// its tree.
type Hit struct {
	Document
	Match
	Bytes int
}

// IndexTexts writes the index of each document that changed since it was
// written last, for the search, and answers how many it read. It acts
// for nobody: a round of the module calls it. A document that fails does
// not hold up the others, in this round or the next.
func (s *Service) IndexTexts(ctx context.Context) (int, error) {
	ids, err := s.store.Unindexed(ctx, SchemaVersion, indexedPerRound)
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, id := range ids {
		d, x, err := s.index(ctx, id)
		if err == nil {
			err = s.store.SetIndex(ctx, d, x)
		}
		switch {
		case err == nil:
			n++
		case ctx.Err() != nil:
			return n, ctx.Err()
		case !unread(err):
			errs = append(errs, fmt.Errorf("documents: index %s: %w", id, err), s.store.IndexFailed(ctx, id, s.now()))
		}
	}
	return n, errors.Join(errs...)
}

// index is a document's index, made from its text as it is now.
func (s *Service) index(ctx context.Context, id uuid.UUID) (Document, Index, error) {
	d, tree, err := s.read(ctx, id)
	if err != nil {
		return Document{}, Index{}, err
	}
	return d, indexOf(d.Title, tree.Texts()), nil
}

// unread are the documents a search and a round pass over: gone meanwhile,
// or written by a later release, which indexes them itself.
func unread(err error) bool { return errors.Is(err, ErrNotFound) || errors.Is(err, ErrNewer) }

// Kind, Scope and FindTexts implement search.Texts.
func (s *Service) Kind() search.TextKind { return search.TextDocument }

// Scope is what an API key needs to read a document.
func (s *Service) Scope() string { return identity.ScopeChannelDocumentsRead }

// FindTexts finds the documents with the words by the index, which shows
// only those it is not behind of. Of those people write in right now it
// looks at a few as they are, so it shows no text that is deleted. One it
// cannot read is left out.
func (s *Service) FindTexts(ctx context.Context, q search.TextQuery) ([]search.TextHit, error) {
	f := Found{
		Phrases: phrases(q.Words), Any: q.Any, ByRank: q.ByRank, ChannelIDs: q.ChannelIDs, Since: q.Since, Until: q.Until, Limit: q.Limit,
	}
	if len(f.Phrases) == 0 || !q.Any && len(f.Phrases) < len(q.Words) {
		return nil, nil
	}
	hits, err := s.store.Find(ctx, f)
	if err != nil {
		return nil, err
	}
	f.Behind, f.Limit = true, maxBehind
	behind, err := s.store.Find(ctx, f)
	if err != nil {
		return nil, err
	}
	for _, old := range behind {
		// One changed between the two queries is in both.
		hits = slices.DeleteFunc(hits, func(h Hit) bool { return h.ID == old.ID })
		now, ok, err := s.current(ctx, old, f)
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case err != nil && !unread(err):
			s.logger.LogAttrs(ctx, slog.LevelError, "search leaves a document out", slog.String("documentId", old.ID.String()), slog.Any("error", err))
		case ok:
			hits = append(hits, now)
		}
	}
	out := make([]search.TextHit, len(hits))
	for i, h := range hits {
		out[i] = search.TextHit{
			Kind: search.TextDocument, ID: h.ID, ChannelID: h.ChannelID, MessageID: h.MessageID, Title: h.Title,
			Found: h.Found, Text: h.Text, At: h.UpdatedAt,
		}
		if h.Place != TitlePlace {
			out[i].Block = new(h.Place)
		}
	}
	return out, nil
}

// current is a hit of an index behind its document as the document is now,
// false when it no longer matches.
func (s *Service) current(ctx context.Context, h Hit, f Found) (Hit, bool, error) {
	d, tree, err := s.read(ctx, h.ID)
	if err != nil {
		return Hit{}, false, err
	}
	texts := tree.Texts()
	if h.Bytes <= maxBehindBytes {
		m, ok := indexOf(d.Title, texts).Match(f)
		return Hit{Document: d, Match: m}, ok, nil
	}
	m, ok := h.stands(d.Title, texts, f)
	return Hit{Document: d, Match: m}, ok, nil
}

// stands looks for what h shows in the texts as they are now: the block
// that reads as the index says, wherever it stands, or the one in its
// place, with as many of the phrases as there were. Where the match was the
// title, the title must still have one. The phrases h found elsewhere are
// not looked for again.
func (h Hit) stands(title string, texts []string, f Found) (Match, bool) {
	f.Any = true
	if h.Place == TitlePlace {
		// A title is shown with the document's beginning.
		m, ok := indexOf(title, nil).Match(f)
		for _, text := range texts {
			if start := pieces(strings.TrimSpace(text)); len(start) > 0 {
				m.Text = start[0]
				break
			}
		}
		return Match{Found: h.Found, Place: TitlePlace, Text: m.Text}, ok
	}
	was, _ := indexOf("", []string{h.Text}).Match(f)
	same := slices.IndexFunc(texts, func(text string) bool {
		return slices.Contains(pieces(strings.TrimSpace(strings.ReplaceAll(text, "\x00", " "))), h.Text)
	})
	for _, place := range []int{same, h.Place} {
		if place < 0 || place >= len(texts) {
			continue
		}
		if m, _ := indexOf("", texts[place:place+1]).Match(f); m.Found >= was.Found {
			return Match{Found: h.Found, Place: place, Text: m.Text}, true
		}
	}
	return Match{}, false
}
