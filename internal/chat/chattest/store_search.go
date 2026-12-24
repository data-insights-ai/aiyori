// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// Search implements chat.Store with the rules of the postgres queries;
// the rank is the number of matching words (search.MatchCount).
func (s *Store) Search(_ context.Context, p search.SearchParams) ([]search.SearchHit, error) {
	defer s.lock()()
	var out []search.SearchHit
	for _, m := range s.data.messages {
		if !s.searchable(m, p) {
			continue
		}
		hit := search.SearchHit{Message: m}
		if len(p.Words) > 0 {
			// An open answer is indexed once it closes.
			versions := s.data.versions[m.ID]
			if len(versions) == 0 && len(m.Cards) == 0 || m.Answer.Open() {
				continue
			}
			if hit.Rank = float32(search.MatchCount(indexed(m, versions), p.Words)); hit.Rank == 0 {
				continue
			}
		}
		if p.After.ID == (uuid.UUID{}) || before(key(hit, p.ByRank), hit.ID, p.After) {
			out = append(out, hit)
		}
	}
	slices.SortFunc(out, func(a, b search.SearchHit) int {
		return cmp.Or(cmp.Compare(key(b, p.ByRank), key(a, p.ByRank)), b.ID.Compare(a.ID))
	})
	return out[:min(p.Limit, len(out))], nil
}

// key is what a hit sorts by before its id: its rank by relevance, 0
// newest first.
func key(h search.SearchHit, byRank bool) float32 {
	if byRank {
		return h.Rank
	}
	return 0
}

// before reports whether a hit of this key and id comes after the cursor
// in the search's order.
func before(k float32, id uuid.UUID, c search.SearchCursor) bool {
	return k < c.Rank || k == c.Rank && id.Compare(c.ID) < 0
}

// searchable holds access and the filters, as the queries' WHERE clauses do.
func (s *Store) searchable(m chat.Message, p search.SearchParams) bool {
	c := s.data.channels[m.ChannelID]
	_, member := s.data.members[[2]uuid.UUID{c.ID, p.UserID}]
	switch {
	case m.Deleted(), m.System != nil, c.Encrypted, !member && (c.Kind != chat.KindPublic || !p.PublicReads):
		return false
	case len(p.ChannelIDs) > 0 && !slices.Contains(p.ChannelIDs, c.ID),
		len(p.AuthorIDs) > 0 && !slices.Contains(p.AuthorIDs, m.AuthorID):
		return false
	case !p.Since.IsZero() && m.CreatedAt.Before(p.Since), !p.Until.IsZero() && !m.CreatedAt.Before(p.Until):
		return false
	case p.HasFile && !s.hasFile(m.ID), p.InThread && !m.Reply() && !s.hasReplies(m.ID):
		return false
	}
	return true
}

func (s *Store) hasFile(messageID uuid.UUID) bool {
	for _, a := range s.data.files {
		if a.MessageID == messageID && a.DeletedAt == nil {
			return true
		}
	}
	return false
}

func (s *Store) hasReplies(rootID uuid.UUID) bool {
	for _, r := range s.data.messages {
		if r.ThreadRootID == rootID && !r.Deleted() {
			return true
		}
	}
	return false
}

// Names is a search.Names over display names, for the tests of from:.
type Names map[uuid.UUID]string

// Named implements search.Names.
func (n Names) Named(_ context.Context, names []string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for id, display := range n {
		if slices.ContainsFunc(names, func(name string) bool {
			return strings.Contains(" "+strings.ToLower(display), " "+strings.ToLower(name))
		}) {
			out = append(out, id)
		}
	}
	return out, nil
}

// ChannelIDsByName implements chat.Store.
func (s *Store) ChannelIDsByName(_ context.Context, names []string) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, c := range s.data.channels {
		if c.Name != "" && slices.Contains(names, c.Name) {
			out = append(out, c.ID)
		}
	}
	return out, nil
}

// AudienceChannels implements chat.Store.
func (s *Store) AudienceChannels(_ context.Context, audience search.Audience, among []uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, c := range s.data.channels {
		if s.forAudience(c, audience) && (len(among) == 0 || slices.Contains(among, c.ID)) {
			out = append(out, c.ID)
		}
	}
	return out, nil
}

// indexed is what the search index holds of a message: its newest text
// and the text of its cards, as chat.index_message indexes them.
func indexed(m chat.Message, versions []chat.Version) string {
	text := rich.CardsText(m.Cards)
	if len(versions) > 0 {
		text = versions[len(versions)-1].Markdown + "\n" + text
	}
	return text
}
