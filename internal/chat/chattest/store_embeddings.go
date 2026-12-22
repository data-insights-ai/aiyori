// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// embedding is a message's vector and what it was made from.
type embedding struct {
	version int
	model   string
	vector  []float32
	at      time.Time
	// queuedAt is when the message was queued for the vector.
	queuedAt time.Time
}

// current returns m's vector while it counts: m is not deleted, its
// channel not encrypted and the vector is of its current text, as the
// triggers of the postgres store keep it.
func (s *Store) current(m chat.Message) (embedding, bool) {
	e, ok := s.data.embeddings[m.ID]
	versions := s.data.versions[m.ID]
	if !ok || m.Deleted() || s.data.channels[m.ChannelID].Encrypted || len(versions) == 0 {
		return embedding{}, false
	}
	return e, versions[len(versions)-1].Number == e.version
}

// SearchWorkspace implements chat.Store with the rules of the postgres
// queries: any word matches (rank search.MatchCount), and the vectors by
// cosine distance.
func (s *Store) SearchWorkspace(_ context.Context, p search.WorkspaceParams) (byWords, byMeaning []search.SearchHit, err error) {
	defer s.lock()()
	for _, m := range s.data.messages {
		if !s.readable(m, p) {
			continue
		}
		if versions := s.data.versions[m.ID]; (len(versions) > 0 || len(m.Cards) > 0) && !m.Answer.Open() && len(p.Words) > 0 {
			if n := anyMatch(indexed(m, versions), p.Words); n > 0 {
				byWords = append(byWords, search.SearchHit{Message: m, Rank: float32(n)})
			}
		}
		if e, ok := s.current(m); ok && len(p.Vector) > 0 && e.model == p.Model {
			byMeaning = append(byMeaning, search.SearchHit{Message: m, Rank: 1 - cosineDistance(e.vector, p.Vector)})
		}
	}
	best := func(a, b search.SearchHit) int { return cmp.Or(cmp.Compare(b.Rank, a.Rank), b.ID.Compare(a.ID)) }
	slices.SortFunc(byWords, best)
	slices.SortFunc(byMeaning, best)
	return byWords[:min(p.Limit, len(byWords))], byMeaning[:min(p.Limit, len(byMeaning))], nil
}

// anyMatch counts the words of three letters or more that text matches.
func anyMatch(text string, words []string) int {
	n := 0
	for _, w := range words {
		if len([]rune(w)) >= 3 {
			n += search.MatchCount(text, []string{w})
		}
	}
	return n
}

// readable holds the audience and the filters, as the queries' WHERE
// clauses do.
func (s *Store) readable(m chat.Message, p search.WorkspaceParams) bool {
	c := s.data.channels[m.ChannelID]
	if !s.forAudience(c, p.Audience) {
		return false
	}
	// Everyone of the audience reads c, so its first one passes the
	// membership check of searchable.
	filters := p.SearchParams
	filters.UserID, filters.PublicReads = p.Audience.IDs[0], true
	return s.searchable(m, filters)
}

// forAudience reports whether the audience reads c, as the store's
// queries do: never a private channel when the audience is everyone; a
// public channel unless a guest is in it; else one every account of the
// audience is a member of.
func (s *Store) forAudience(c chat.Channel, audience search.Audience) bool {
	if c.Encrypted || len(audience.IDs) == 0 || audience.PublicOnly && c.Kind != chat.KindPublic {
		return false
	}
	if c.Kind == chat.KindPublic && audience.PublicReads {
		return true
	}
	for _, id := range audience.IDs {
		if _, member := s.data.members[[2]uuid.UUID{c.ID, id}]; !member {
			return false
		}
	}
	return true
}

func cosineDistance(a, b []float32) float32 {
	var dot, na, nb float64
	for i := range min(len(a), len(b)) {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 1
	}
	return float32(1 - dot/(math.Sqrt(na)*math.Sqrt(nb)))
}

// CitableMessages implements chat.Store.
func (s *Store) CitableMessages(_ context.Context, audience search.Audience, ids []uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, id := range ids {
		m, ok := s.data.messages[id]
		if ok && !m.Deleted() && s.forAudience(s.data.channels[m.ChannelID], audience) {
			out = append(out, id)
		}
	}
	return out, nil
}

// QueuedEmbeddings implements chat.Store: a message is queued while it
// could have a vector and has none of its current text.
func (s *Store) QueuedEmbeddings(_ context.Context, skip []search.Pair, limit int) ([]search.Queued, error) {
	defer s.lock()()
	var out []search.Queued
	for _, m := range s.data.messages {
		c := s.data.channels[m.ChannelID]
		_, has := s.current(m)
		switch {
		case has, m.Deleted(), m.System != nil, c.Encrypted, m.Answer.Open(),
			slices.Contains(skip, search.Pair{ChannelID: m.ChannelID, AuthorID: m.AuthorID}),
			len(s.data.versions[m.ID]) == 0 && !s.data.textless[m.ID]:
			continue
		}
		q := search.Queued{MessageID: m.ID, QueuedAt: m.CreatedAt, ChannelID: m.ChannelID, Direct: c.Kind == chat.KindDirect, AuthorID: m.AuthorID}
		if versions := s.data.versions[m.ID]; len(versions) > 0 {
			q.Version = versions[len(versions)-1].Number
		}
		out = append(out, q)
	}
	slices.SortFunc(out, func(a, b search.Queued) int { return b.MessageID.Compare(a.MessageID) })
	return out[:min(limit, len(out))], nil
}

// DropQueued implements chat.Store: a message without text leaves the
// queue, unless it was queued again since (here, when it was created);
// one with text stays on it while it has no vector of it.
func (s *Store) DropQueued(_ context.Context, queued []search.Queued) error {
	defer s.lock()()
	for _, q := range queued {
		if !s.data.messages[q.MessageID].CreatedAt.After(q.QueuedAt) {
			delete(s.data.textless, q.MessageID)
		}
	}
	return nil
}

// SaveEmbedding implements chat.Store with the checks of
// chat.save_embedding.
func (s *Store) SaveEmbedding(_ context.Context, e search.Embedding, current string, at time.Time) (bool, error) {
	defer s.lock()()
	if e.Model != current {
		return false, nil
	}
	m, ok := s.data.messages[e.Queued.MessageID]
	versions := s.data.versions[e.Queued.MessageID]
	if !ok || m.Deleted() || s.data.channels[m.ChannelID].Encrypted || len(versions) == 0 || versions[len(versions)-1].Number != e.Queued.Version {
		return false, nil
	}
	s.data.embeddings[m.ID] = embedding{version: e.Queued.Version, model: e.Model, vector: slices.Clone(e.Vector), at: at, queuedAt: e.Queued.QueuedAt}
	return true, nil
}

// ResetEmbeddings implements chat.Store: it queues the messages without
// text too.
func (s *Store) ResetEmbeddings(context.Context, time.Time) error {
	defer s.lock()()
	clear(s.data.embeddings)
	for id := range s.data.messages {
		if len(s.data.versions[id]) == 0 {
			s.data.textless[id] = true
		}
	}
	return nil
}

// EmbeddingsOf implements chat.Store.
func (s *Store) EmbeddingsOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]chat.EmbeddingInfo, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.EmbeddingInfo{}
	for _, id := range ids {
		if e, ok := s.current(s.data.messages[id]); ok {
			out[id] = chat.EmbeddingInfo{Model: e.model, EmbeddedAt: e.at}
		}
	}
	return out, nil
}

// Embedded reports the model of the vector a message has now, "" for
// none; tests read it.
func (s *Store) Embedded(id uuid.UUID) string {
	defer s.lock()()
	e, ok := s.current(s.data.messages[id])
	if !ok {
		return ""
	}
	return e.model
}
