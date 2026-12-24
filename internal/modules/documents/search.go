// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	// A search reads at most maxBehind documents the index is behind of,
	// each of at most maxBehindBytes: a large tree costs many times its
	// size to parse. The others are left out until the next round.
	maxBehind      = 3
	maxBehindBytes = 128 << 10
)

// Found is what the store looks for: documents of ChannelIDs changed in
// [Since, Until) with every one of Phrases in the index, or with Any of
// them; the newest change first, or ByRank those with the most of the
// phrases first, then those that have their words most often.
type Found struct {
	Phrases      [][]string
	Any, ByRank  bool
	ChannelIDs   []uuid.UUID
	Since, Until time.Time
	Limit        int
}

// Hit is a document the store found and what of it matched.
type Hit struct {
	Document
	Match
}

// IndexTexts writes the index of each document that changed since it was
// written last, for the search, and answers how many it read. It acts
// for nobody: a round of the module calls it. One document that fails does
// not hold up the others.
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
		if err != nil && !unread(err) {
			errs = append(errs, fmt.Errorf("documents: index %s: %w", id, err))
		}
		if err == nil {
			n++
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
// only those it is not behind of, so deleted words are not found. Of those
// people write in right now it reads a few small ones as they are.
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
	f.Limit = maxBehind
	behind, err := s.store.Behind(ctx, f, maxBehindBytes)
	if err != nil {
		return nil, err
	}
	for _, id := range behind {
		// One changed between the two queries is in both.
		hits = slices.DeleteFunc(hits, func(h Hit) bool { return h.ID == id })
		d, x, err := s.index(ctx, id)
		if err != nil && !unread(err) {
			return nil, err
		}
		if m, ok := x.Match(f); err == nil && ok {
			hits = append(hits, Hit{d, m})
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
