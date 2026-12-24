// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

const (
	// IndexEvery is how often IndexTexts looks for changed documents.
	IndexEvery = 15 * time.Second
	// indexedPerRound bounds one round; the next goes on.
	indexedPerRound = 100
	// maxWord cuts a word of the index, and maxWords bounds all of a
	// document's in bytes: PostgreSQL refuses an index over a mebibyte. The
	// words past it are not found.
	maxWord  = 64
	maxWords = 512 << 10
)

// Found is what the store looks for: documents of ChannelIDs changed in
// [Since, Until) with every one of Words in the index, or with Any of them.
type Found struct {
	Words        []string
	Any          bool
	ChannelIDs   []uuid.UUID
	Since, Until time.Time
	Limit        int
}

// IndexTexts writes the words of each document that changed since they were
// written last, for the search, and answers how many it indexed. It acts
// for nobody: a round of the module calls it. One document that fails does
// not hold up the others.
func (s *Service) IndexTexts(ctx context.Context) (int, error) {
	ids, err := s.store.Unindexed(ctx, indexedPerRound)
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, id := range ids {
		d, tree, err := s.read(ctx, id)
		if err == nil {
			err = s.store.SetWords(ctx, d, indexed(append(tree.Texts(), d.Title)))
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			errs = append(errs, fmt.Errorf("documents: index %s: %w", id, err))
		}
		if err == nil {
			n++
		}
	}
	return n, errors.Join(errs...)
}

// indexed are the words of texts as the search folds them, each once.
func indexed(texts []string) []string {
	out, seen, size := []string{}, map[string]bool{}, 0
	for _, t := range texts {
		for _, w := range cut(search.Words(t)) {
			if seen[w] {
				continue
			}
			if size += len(w); size > maxWords {
				return out
			}
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

func cut(words []string) []string {
	for i, w := range words {
		if r := []rune(w); len(r) > maxWord {
			words[i] = string(r[:maxWord])
		}
	}
	return words
}

// Kind, Scope and FindTexts implement search.Texts.
func (s *Service) Kind() search.TextKind { return search.TextDocument }

// Scope is what an API key needs to read a document.
func (s *Service) Scope() string { return identity.ScopeChannelDocumentsRead }

// FindTexts finds the documents with the words by the index and reads each
// as it is now, so words deleted since are not found. A hit is the
// document's block with the most of them, or the title when no block has
// as many.
func (s *Service) FindTexts(ctx context.Context, q search.TextQuery) ([]search.TextHit, error) {
	list, err := s.store.Find(ctx, Found{
		Words: cut(search.Words(strings.Join(q.Words, " "))), Any: q.Any, ChannelIDs: q.ChannelIDs, Since: q.Since, Until: q.Until, Limit: q.Limit,
	})
	if err != nil {
		return nil, err
	}
	var out []search.TextHit
	for _, id := range list {
		d, tree, err := s.read(ctx, id)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNewer) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if h, ok := hit(d, tree, q); ok {
			out = append(out, h)
		}
	}
	return out, nil
}

// hit is what of a document has the words of q, false when it lacks them.
func hit(d Document, tree engine.Doc, q search.TextQuery) (search.TextHit, bool) {
	h := search.TextHit{
		Kind: search.TextDocument, ID: d.ID, ChannelID: d.ChannelID, MessageID: d.MessageID, Title: d.Title, At: d.UpdatedAt,
	}
	found := search.Matches(d.Title, q.Words)
	best, bestTimes := distinct(found), 0
	texts := tree.Texts()
	for i, text := range texts {
		if h.Text == "" {
			h.Text = strings.TrimSpace(text)
		}
		in := search.Matches(text, q.Words)
		n, times := distinct(in), 0
		for j := range in {
			found[j] += in[j]
			times += in[j]
		}
		if n > best || n > 0 && n == best && times > bestTimes {
			best, bestTimes, h.Block = n, times, new(i)
		}
	}
	if h.Block != nil {
		h.Text = texts[*h.Block]
	}
	return h, distinct(found) > 0 && (q.Any || !slices.Contains(found, 0))
}

// distinct is how many words were found at all.
func distinct(found []int) int {
	n := 0
	for _, times := range found {
		if times > 0 {
			n++
		}
	}
	return n
}
