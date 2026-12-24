// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// WithNames lets from: in a search name people; without it from: takes
// only ids and "me".
func WithNames(n Names) Option { return func(s *Service) { s.namer = n } }

// DefaultMaxSearches is how many searches run at once unless
// WithMaxSearches says otherwise.
const DefaultMaxSearches = 4

// WithMaxSearches bounds the searches running at once, and one account
// (with any of its keys) runs one at a time, so long searches cannot take
// the database pool from the rest of the API; more wait until their
// context ends.
func WithMaxSearches(n int) Option { return func(s *Service) { s.maxSearches = n } }

// Order is the order of a search's hits.
type Order string

const (
	// Newest lists the newest hits first; it is the default.
	Newest Order = "newest"
	// Relevance lists the best match of the words first, the newest among
	// equals; filters alone list the newest first.
	Relevance Order = "relevance"
)

// SearchParams is what the store searches: the words and the filters
// with names of channels and people resolved to ids, for whom, in which
// order, and where the page starts. An empty list or a zero time is no
// filter.
type SearchParams struct {
	Words        []string
	ChannelIDs   []uuid.UUID
	AuthorIDs    []uuid.UUID
	Since, Until time.Time
	HasFile      bool
	InThread     bool
	// UserID reads the hits: they come from public channels (PublicReads:
	// the user is no guest) and from channels the user is a member of,
	// never from encrypted ones.
	UserID      uuid.UUID
	PublicReads bool
	// ByRank orders the hits of words by rank first (Relevance); else
	// they are newest first.
	ByRank bool
	After  SearchCursor
	Limit  int
}

// SearchCursor is where a page of hits starts: after the hit with this
// rank and id, in the order rank descending, then id descending; newest
// first, the rank is 0 for every hit. The zero cursor starts at the first
// hit.
type SearchCursor struct {
	Rank float32
	ID   uuid.UUID
}

// cursorAt is the cursor after a hit as the API hands it out: the id
// newest first, the rank and the id by relevance, so a cursor of one
// order is refused in the other.
func cursorAt(byRank bool, h SearchHit) string {
	if !byRank {
		return h.ID.String()
	}
	return fmt.Sprintf("%08x.%s", math.Float32bits(h.Rank), h.ID)
}

func parseSearchCursor(raw string, byRank bool) (SearchCursor, error) {
	if raw == "" {
		return SearchCursor{}, nil
	}
	rank, id, ranked := strings.Cut(raw, ".")
	if ranked != byRank {
		return SearchCursor{}, fmt.Errorf("%w: cursor: made for another sort", chat.ErrInvalidInput)
	}
	if !ranked {
		rank, id = "0", rank
	}
	bits, errRank := strconv.ParseUint(rank, 16, 32)
	parsed, errID := uuid.Parse(id)
	if errRank != nil || errID != nil || parsed == (uuid.UUID{}) {
		return SearchCursor{}, paging.InvalidCursor(chat.ErrInvalidInput)
	}
	return SearchCursor{Rank: math.Float32frombits(uint32(bits)), ID: parsed}, nil
}

// byRank reports whether the order ranks the hits; "" is Newest.
func byRank(o Order) (bool, error) {
	switch o {
	case "", Newest:
		return false, nil
	case Relevance:
		return true, nil
	}
	return false, fmt.Errorf("%w: sort: newest or relevance", chat.ErrInvalidInput)
}

// SearchHit is a message the store found and its rank: how well its text
// matches the words; 0 for a search by filters only, which lists the
// newest first.
type SearchHit struct {
	chat.Message
	Rank float32
}

// SearchResult is a hit with its text, thread and files, and the part of
// its text that matched.
type SearchResult struct {
	chat.MessageView
	Rank    float32
	Snippet []SnippetPart
}

// SearchPage is one page of results, in the order asked for, the
// channels they are in, and the cursor of the next page, "" after the last.
// Texts are the hits outside messages, on the first page alone.
type SearchPage struct {
	Items    []SearchResult
	Texts    []TextResult
	Channels []chat.ChannelView
	Next     string
}

// Search finds messages for the caller (ParseSearch has the syntax of q),
// in the order asked for, only in channels the caller reads: public ones
// and those they are a member of. Being admin opens no private channel, and end-to-end
// encrypted channels have no text to search on the server. The text and
// snippets come through the body reader. The first page also has the texts
// outside messages the caller reads (Texts). A key limited to channels
// searches only those.
func (s *Service) Search(ctx context.Context, q string, order Order, cursor string, limit int) (SearchPage, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return SearchPage{}, err
	}
	query, err := ParseSearch(q)
	if err != nil {
		return SearchPage{}, err
	}
	ranked, err := byRank(order)
	if err != nil {
		return SearchPage{}, err
	}
	after, err := parseSearchCursor(cursor, ranked)
	if err != nil {
		return SearchPage{}, err
	}
	empty := SearchPage{Items: []SearchResult{}, Channels: []chat.ChannelView{}}
	params, found, err := s.searchParams(ctx, p, query)
	if err != nil || !found {
		return empty, err
	}
	release, err := s.searches.Acquire(ctx, p.UserID)
	if err != nil {
		return SearchPage{}, err
	}
	defer release()
	limit = paging.Limit(limit)
	params.ByRank, params.After, params.Limit = ranked, after, limit+1
	hits, err := s.store.Search(ctx, params)
	if err != nil {
		return SearchPage{}, err
	}
	page := empty
	if len(hits) > limit {
		hits = hits[:limit]
		page.Next = cursorAt(ranked, hits[limit-1])
	}
	if err := s.results(ctx, &page, hits, query.Words); err != nil || cursor != "" {
		return page, err
	}
	err = s.findTexts(ctx, &page, textSearch{
		params: params, audience: Audience{IDs: []uuid.UUID{p.UserID}, PublicReads: p.ReadsPublic()}, allows: p.Allows, limit: limit,
	})
	return page, err
}

// searchParams resolves in: names to channel ids and from: names and
// "me" to account ids; found is false when a filter names nothing, so
// nothing can match. A name of a channel the caller may not read
// resolves too, and the store then leaves its messages out.
func (s *Service) searchParams(ctx context.Context, p identity.Principal, q SearchQuery) (SearchParams, bool, error) {
	inSome := len(q.ChannelIDs)+len(q.ChannelNames) > 0
	params := SearchParams{
		Words: q.Words, ChannelIDs: q.ChannelIDs, AuthorIDs: q.AuthorIDs, UserID: p.UserID, PublicReads: p.ReadsPublic(),
		Since: q.Since, Until: q.Until, HasFile: q.HasFile, InThread: q.InThread,
	}
	if len(q.ChannelNames) > 0 {
		ids, err := s.store.ChannelIDsByName(ctx, q.ChannelNames)
		if err != nil {
			return SearchParams{}, false, fmt.Errorf("find channels named in in: %w", err)
		}
		params.ChannelIDs = append(params.ChannelIDs, ids...)
	}
	if q.FromMe {
		params.AuthorIDs = append(params.AuthorIDs, p.UserID)
	}
	if len(q.AuthorNames) > 0 && s.namer != nil {
		ids, err := s.namer.Named(ctx, q.AuthorNames)
		if err != nil {
			return SearchParams{}, false, fmt.Errorf("find people named in from: %w", err)
		}
		params.AuthorIDs = append(params.AuthorIDs, ids...)
	}
	if p.Limited() {
		params.ChannelIDs = reached(p, params.ChannelIDs, inSome)
		inSome = true
	}
	found := (!inSome || len(params.ChannelIDs) > 0) && (!q.fromSomeone() || len(params.AuthorIDs) > 0)
	return params, found, nil
}

// reached holds a key limited to channels to them: those of ids it
// reaches, or all of its channels when the search names none.
func reached(p identity.Principal, ids []uuid.UUID, named bool) []uuid.UUID {
	if !named {
		return slices.Clone(p.Channels)
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !p.Reaches(id) })
}

// results reads the hits' channels as the caller, which checks access a
// second time, and adds text, threads, files and snippets, in the hits'
// order.
func (s *Service) results(ctx context.Context, page *SearchPage, hits []SearchHit, words []string) error {
	byChannel := map[uuid.UUID][]chat.Message{}
	var order []uuid.UUID
	for _, h := range hits {
		if _, seen := byChannel[h.ChannelID]; !seen {
			order = append(order, h.ChannelID)
		}
		byChannel[h.ChannelID] = append(byChannel[h.ChannelID], h.Message)
	}
	views := map[uuid.UUID]chat.MessageView{}
	for _, id := range order {
		a, err := s.k.AccessTo(ctx, id)
		if errors.Is(err, chat.ErrNotFound) || err == nil && a.Channel.Encrypted {
			continue
		}
		if err != nil {
			return err
		}
		listed, err := s.k.Page(ctx, a.Channel, byChannel[id], len(byChannel[id]))
		if err != nil {
			return err
		}
		for _, v := range listed.Items {
			views[v.ID] = v
		}
		page.Channels = append(page.Channels, a.View())
	}
	for _, h := range hits {
		if v, ok := views[h.ID]; ok {
			page.Items = append(page.Items, SearchResult{MessageView: v, Rank: h.Rank, Snippet: snippet(shown(v), words)})
		}
	}
	return nil
}
