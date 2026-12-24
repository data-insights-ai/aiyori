// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxTexts bounds the hits outside messages of one search.
const MaxTexts = 10

// minAnyWord is the shortest word that counts where any word of a question
// does; the workspace search drops shorter ones (postgres/search).
const minAnyWord = 3

// TextKind says what a text outside messages is.
type TextKind string

// The kinds of texts.
const (
	// TextDocument is a document of a conversation: its title or a block.
	TextDocument TextKind = "document"
	// TextEntry is an entry of a conversation's record.
	TextEntry TextKind = "entry"
)

// Texts are what a module keeps of conversations outside their messages and
// lets the search find (docs/explanation/documents-and-polls.md, "Search").
// The search asks only for channels its audience reads and checks each hit
// again; the source leaves out what is no longer there or does not count yet.
type Texts interface {
	// Kind is what the source keeps, Scope what an API key needs to read it.
	Kind() TextKind
	Scope() string
	// FindTexts lists about q.Limit hits, the newest, or ByRank those with
	// the most of the words, whatever their order. It checks no caller.
	FindTexts(ctx context.Context, q TextQuery) ([]TextHit, error)
}

// TextQuery asks a source for the texts with every word of Words, or with
// Any of them, by the search's rules (Matches), in one of ChannelIDs and
// changed in [Since, Until), a zero time for no bound. Which hits the Limit
// keeps, ByRank decides.
type TextQuery struct {
	Words        []string
	Any, ByRank  bool
	ChannelIDs   []uuid.UUID
	Since, Until time.Time
	Limit        int
}

// TextHit is a text a source found: a document's best block or an entry.
type TextHit struct {
	Kind      TextKind
	ID        uuid.UUID
	ChannelID uuid.UUID
	// MessageID is the document's message, or the one an entry came from,
	// zero without one.
	MessageID uuid.UUID
	// Title is a document's; EntryKind an entry's kind (decision, …).
	Title     string
	EntryKind string
	// Block is the place of the block among the document's blocks of text,
	// from 0; nil when only the title has the words.
	Block *int
	Text  string
	// Found is how many of the words the whole of a document has, of which
	// Text is a part; 0 for a hit whose Text is all there is.
	Found int
	// At is when the text last changed.
	At time.Time
}

// TextResult is a hit outside messages with its rank and the part of its
// text that matched.
type TextResult struct {
	TextHit
	Rank    float32
	Snippet []SnippetPart
}

// SetTexts makes the search find the texts of sources, which it asks at
// each search, so a module switched off meanwhile is left out.
func (s *Service) SetTexts(sources func() []Texts) { s.texts = sources }

// textSearch is one search of the texts: for whom, of which conversation
// (the caller's access to it, zero for the caller alone) and by which
// scopes.
type textSearch struct {
	params   SearchParams
	audience Audience
	within   chat.Access
	allows   func(scope string) bool
	anyWord  bool
	limit    int
}

// aboutMessages reports filters only a message can pass: its author, its
// files and its thread.
func (p SearchParams) aboutMessages() bool { return len(p.AuthorIDs) > 0 || p.HasFile || p.InThread }

// DefaultTextsTimeout is how long the search waits for the texts outside
// messages unless WithTextsTimeout says otherwise.
const DefaultTextsTimeout = 5 * time.Second

// WithTextsTimeout bounds how long one search looks for texts outside
// messages, all sources together: they are asked at once.
func WithTextsTimeout(d time.Duration) Option { return func(s *Service) { s.textsTimeout = d } }

// withTexts is page with the hits outside messages. They come beside the
// messages: when they fail or are late, the page is whole without them, and
// only the caller who gave up ends the search.
func (s *Service) withTexts(ctx context.Context, page SearchPage, t textSearch) (SearchPage, error) {
	late, cancel := context.WithTimeout(ctx, s.textsTimeout)
	defer cancel()
	with := page
	with.Channels = slices.Clone(page.Channels)
	err := s.findTexts(late, &with, t)
	if ctx.Err() != nil {
		return page, ctx.Err()
	}
	if err != nil {
		s.k.Logger().WarnContext(ctx, "search without texts outside messages", slog.Any("error", err))
		return page, nil
	}
	return with, nil
}

// findTexts adds the hits outside messages to page, with their channels.
// The audience's channels are read first and the sources asked for those
// alone; each hit's channel and message are checked again.
func (s *Service) findTexts(ctx context.Context, page *SearchPage, t textSearch) error {
	words := t.params.Words
	if t.anyWord {
		words = slices.DeleteFunc(slices.Clone(words), func(w string) bool { return utf8.RuneCountInString(w) < minAnyWord })
	}
	sources := slices.DeleteFunc(s.texts(), func(x Texts) bool { return !t.allows(x.Scope()) || !t.reads(x.Kind()) })
	if len(words) == 0 || t.params.aboutMessages() || len(sources) == 0 {
		return nil
	}
	channels, err := s.store.AudienceChannels(ctx, t.audience, t.params.ChannelIDs)
	if err != nil || len(channels) == 0 {
		return err
	}
	q := TextQuery{Words: words, Any: t.anyWord, ByRank: t.params.ByRank, ChannelIDs: channels, Since: t.params.Since, Until: t.params.Until, Limit: 2 * MaxTexts}
	var hits []TextResult
	for _, h := range s.ask(ctx, sources, q) {
		if rank := textRank(h, words, t.anyWord); rank > 0 && slices.Contains(channels, h.ChannelID) {
			hits = append(hits, TextResult{TextHit: h, Rank: rank, Snippet: snippet(h.Text, words)})
		}
	}
	if hits, err = s.readTexts(ctx, t.within, hits); err != nil {
		return err
	}
	slices.SortFunc(hits, func(a, b TextResult) int {
		byRank := 0
		if t.params.ByRank {
			byRank = cmp.Compare(b.Rank, a.Rank)
		}
		return cmp.Or(byRank, b.At.Compare(a.At), b.ID.Compare(a.ID))
	})
	page.Texts = hits[:min(len(hits), t.limit, MaxTexts)]
	return s.textChannels(ctx, page, t.within.Channel.ID != uuid.UUID{})
}

// ask asks every source at once and leaves out one that fails or is late.
// A fifth of the time stays for checking the hits of the others.
func (s *Service) ask(ctx context.Context, sources []Texts, q TextQuery) []TextHit {
	ctx, cancel := context.WithTimeout(ctx, s.textsTimeout*4/5)
	defer cancel()
	found := make([][]TextHit, len(sources))
	var asked sync.WaitGroup
	for i, source := range sources {
		asked.Go(func() {
			hits, err := source.FindTexts(ctx, q)
			if err != nil {
				s.k.Logger().WarnContext(ctx, "search without a source of texts", slog.String("kind", string(source.Kind())), slog.Any("error", err))
				return
			}
			found[i] = hits
		})
	}
	asked.Wait()
	return slices.Concat(found...)
}

// reads reports whether an agent that is no member of the conversation it
// answers in finds texts of this kind at all: documents only by a grant
// that takes them in (ADR 0040).
func (t textSearch) reads(kind TextKind) bool {
	return kind != TextDocument || t.within.Channel.ID == (uuid.UUID{}) || t.within.CanRead() ||
		slices.ContainsFunc(t.within.Invocations, func(i chat.Invocation) bool {
			return i.Grant.Documents && i.Grant.Reach == chat.ReachConversation
		})
}

// textRank orders the hits of every source alike: by how many of the words
// a text has, then by how often; 0 for one that has none, or not every one
// where each must be there. A document's words may stand in other blocks
// than the one shown (TextHit.Found).
func textRank(h TextHit, words []string, anyWord bool) float32 {
	found, times := 0, 0
	for _, n := range Matches(h.Title+"\n"+h.Text, words) {
		times += n
		if n > 0 {
			found++
		}
	}
	found = max(found, h.Found)
	if found == 0 || !anyWord && found < len(words) {
		return 0
	}
	return float32(found) + float32(times)/float32(times+1)
}

// readTexts keeps the hits whose message is still there and which an agent
// that is no member of its conversation may read: of that conversation the
// documents its grant reads, and none of its record.
func (s *Service) readTexts(ctx context.Context, within chat.Access, hits []TextResult) ([]TextResult, error) {
	var ids []uuid.UUID
	for _, h := range hits {
		if h.Kind == TextDocument {
			ids = append(ids, h.MessageID)
		}
	}
	messages := map[uuid.UUID]chat.Message{}
	if len(ids) > 0 {
		list, err := s.k.Store().MessagesByID(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, m := range list {
			messages[m.ID] = m
		}
	}
	return slices.DeleteFunc(hits, func(h TextResult) bool {
		own := h.ChannelID == within.Channel.ID && !within.CanRead()
		if h.Kind != TextDocument {
			return own
		}
		m, ok := messages[h.MessageID]
		return !ok || m.Deleted() || m.ChannelID != h.ChannelID || own && !within.ReadsDocument(m)
	}), nil
}

// textChannels adds the texts' channels to page and drops the texts of
// those that are gone, encrypted or, for the caller alone, no longer read.
func (s *Service) textChannels(ctx context.Context, page *SearchPage, forAudience bool) error {
	gone := map[uuid.UUID]bool{}
	for _, h := range page.Texts {
		listed := slices.ContainsFunc(page.Channels, func(c chat.ChannelView) bool { return c.ID == h.ChannelID })
		if listed || gone[h.ChannelID] {
			continue
		}
		view, err := s.textChannel(ctx, h.ChannelID, forAudience)
		if err != nil && !errors.Is(err, chat.ErrNotFound) {
			return err
		}
		if err != nil || view.Encrypted {
			gone[h.ChannelID] = true
			continue
		}
		page.Channels = append(page.Channels, view)
	}
	page.Texts = slices.DeleteFunc(page.Texts, func(h TextResult) bool { return gone[h.ChannelID] })
	return nil
}

func (s *Service) textChannel(ctx context.Context, id uuid.UUID, forAudience bool) (chat.ChannelView, error) {
	if forAudience {
		c, err := s.k.Store().ChannelByID(ctx, id)
		return chat.ChannelView{Channel: c}, err
	}
	a, err := s.k.AccessTo(ctx, id)
	return a.View(), err
}

// allowed is what the caller's credential may read, held besides to the
// scopes of the key that asked for the run, if one did.
func allowed(p identity.Principal, asker func(string) bool) func(string) bool {
	return func(scope string) bool { return p.Allows(scope) && (asker == nil || asker(scope)) }
}
