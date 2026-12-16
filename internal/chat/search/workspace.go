// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxWorkspaceHits bounds the hits of one workspace search.
const MaxWorkspaceHits = 20

// rrfK is the constant of reciprocal rank fusion: a hit's score is the
// sum of 1/(rrfK+rank) over the lists that hold it, so a hit both
// searches find comes first and neither list's scale matters.
const rrfK = 60

// WorkspaceQuery is a question to the workspace search: its words and
// filters as for Search (ParseSearch), and the vector of its words
// (QuestionText) by the organization's embedding model, nil for the
// words alone. Within is the conversation an assistant answers in: then
// every account in it but its assistants must read a hit; zero for the caller alone.
type WorkspaceQuery struct {
	Q      string
	Vector []float32
	// Model is the Vector's model, "provider/model".
	Model  string
	Within uuid.UUID
	Limit  int
}

// Audience is who reads what a workspace search finds: IDs, every one
// of whom must read a hit's channel, and with PublicOnly anyone at all,
// so only public channels count, never a private one (an answer in a
// public channel, which people outside it read too). PublicReads lets a
// public channel count without the audience in it: false when a guest is
// in the audience (ADR 0019), which then reads only the channels all of it
// is in. Without IDs it finds nothing.
type Audience struct {
	IDs         []uuid.UUID
	PublicOnly  bool
	PublicReads bool
}

// WorkspaceParams is what the store searches: the filters of
// SearchParams (its UserID unused), the audience that reads a hit, and
// the question's vector of a model; a nil Vector searches the words
// alone.
type WorkspaceParams struct {
	SearchParams
	Audience Audience
	Vector   []float32
	Model    string
}

// QuestionText is the words of a question without its filters, the text
// whose vector the workspace search compares; "" when it has none.
func QuestionText(q string) (string, error) {
	parsed, err := ParseSearch(q)
	if err != nil {
		return "", err
	}
	return strings.Join(parsed.Words, " "), nil
}

// SearchWorkspace finds the messages that answer a question best: those
// whose words match any of the question's, and those whose vector is
// nearest to the question's, fused by rank. It reads for an audience,
// filtered in the store's query before any text is read: the caller, or
// with Within every account of that conversation but its assistants, which the caller must
// read. Public channels count for everyone; being admin opens nothing;
// end-to-end encrypted channels have no text or vector on the server.
// The text comes through the body reader. A key limited to channels
// searches only those.
func (s *Service) SearchWorkspace(ctx context.Context, q WorkspaceQuery) (SearchPage, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return SearchPage{}, err
	}
	query, err := ParseSearch(q.Q)
	if err != nil {
		return SearchPage{}, err
	}
	empty := SearchPage{Items: []SearchResult{}, Channels: []chat.ChannelView{}}
	audience, err := s.audience(ctx, p, q.Within)
	if err != nil || len(audience.IDs) == 0 {
		return empty, err
	}
	params, found, err := s.searchParams(ctx, p, query)
	if err != nil || !found {
		return empty, err
	}
	release, err := s.searches.Acquire(ctx, p.UserID)
	if err != nil {
		return SearchPage{}, err
	}
	defer release()
	limit := min(cmp.Or(q.Limit, 10), MaxWorkspaceHits)
	params.Limit = min(4*limit, 50)
	wp := WorkspaceParams{SearchParams: params, Audience: audience, Model: q.Model}
	if len(q.Vector) > 0 && q.Model != "" {
		wp.Vector = q.Vector
	}
	byWords, byMeaning, err := s.store.SearchWorkspace(ctx, wp)
	if err != nil {
		return SearchPage{}, err
	}
	hits := fused(limit, byWords, byMeaning)
	page := empty
	if q.Within == (uuid.UUID{}) {
		return page, s.results(ctx, &page, hits, query.Words)
	}
	return page, s.audienceResults(ctx, &page, hits, query.Words)
}

// audience is who must read a hit: the caller, or every account in the
// conversation within but its assistants, which the caller must read: a
// service account in it reads the answer too, so it is asked like a
// person (its key may read on). Nobody is asked when only assistants are
// in it.
// Anyone but a guest may read a public conversation, members or not, so
// an answer there reads public channels alone, never a private one,
// whoever its members are. A guest reads no public channel it is not in,
// so with a guest in the conversation only the public channels every
// member is in count.
func (s *Service) audience(ctx context.Context, p identity.Principal, within uuid.UUID) (Audience, error) {
	if within == (uuid.UUID{}) {
		return Audience{IDs: []uuid.UUID{p.UserID}, PublicReads: p.ReadsPublic()}, nil
	}
	a, err := s.k.AccessTo(ctx, within)
	if err != nil {
		return Audience{}, err
	}
	members, err := s.k.Store().MembersOfChannel(ctx, within)
	if err != nil {
		return Audience{}, err
	}
	ids := make([]uuid.UUID, len(members))
	for i, m := range members {
		ids[i] = m.UserID
	}
	kinds, err := s.k.Accounts().Kinds(ctx, ids)
	if err != nil {
		return Audience{}, err
	}
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return kinds[id] == identity.KindAssistant })
	guests, err := s.k.Accounts().Guests(ctx, ids)
	if err != nil {
		return Audience{}, fmt.Errorf("check guests: %w", err)
	}
	return Audience{IDs: ids, PublicOnly: a.Channel.Kind == chat.KindPublic, PublicReads: len(guests) == 0}, nil
}

// fused ranks the hits of both lists by reciprocal rank fusion, best
// first, at most limit; a hit's Rank is its score.
func fused(limit int, lists ...[]SearchHit) []SearchHit {
	score := map[uuid.UUID]float64{}
	byID := map[uuid.UUID]SearchHit{}
	for _, list := range lists {
		for rank, h := range list {
			score[h.ID] += 1 / float64(rrfK+rank+1)
			byID[h.ID] = h
		}
	}
	out := make([]SearchHit, 0, len(byID))
	for id, h := range byID {
		h.Rank = float32(score[id])
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b SearchHit) int {
		return cmp.Or(cmp.Compare(score[b.ID], score[a.ID]), b.ID.Compare(a.ID))
	})
	return out[:min(limit, len(out))]
}

// audienceResults adds text, threads, files and snippets to the hits of
// a search for an audience, in their order. The caller (an assistant)
// need not read the hits' channels: the store's query checked that the
// audience does, and Citable checks again what an answer cites.
func (s *Service) audienceResults(ctx context.Context, page *SearchPage, hits []SearchHit, words []string) error {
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
		c, err := s.k.Store().ChannelByID(ctx, id)
		if errors.Is(err, chat.ErrNotFound) || err == nil && c.Encrypted {
			continue
		}
		if err != nil {
			return err
		}
		listed, err := s.k.Page(ctx, c, byChannel[id], len(byChannel[id]))
		if err != nil {
			return err
		}
		for _, v := range listed.Items {
			views[v.ID] = v
		}
		page.Channels = append(page.Channels, chat.ChannelView{Channel: c})
	}
	for _, h := range hits {
		if v, ok := views[h.ID]; ok {
			page.Items = append(page.Items, SearchResult{MessageView: v, Rank: h.Rank, Snippet: snippet(v.Markdown, words)})
		}
	}
	return nil
}

// Citable returns those of ids that the audience of a workspace search
// reads now: the caller, or with within every account but assistants of that
// conversation, by the rules of SearchWorkspace. An answer links only
// to these: what it cites is checked again when it is written, so a
// message whose channel someone left meanwhile is not linked.
func (s *Service) Citable(ctx context.Context, within uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	audience, err := s.audience(ctx, p, within)
	if errors.Is(err, chat.ErrNotFound) || len(audience.IDs) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	citable, err := s.store.CitableMessages(ctx, audience, ids)
	if err != nil {
		return nil, err
	}
	if p.Limited() {
		citable, err = s.reachable(ctx, p, citable)
	}
	return citable, err
}

// reachable keeps the messages of the channels a key limited to channels
// reaches.
func (s *Service) reachable(ctx context.Context, p identity.Principal, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		m, err := s.k.Store().MessageByID(ctx, id)
		if err != nil && !errors.Is(err, chat.ErrNotFound) {
			return nil, err
		}
		if err == nil && p.Reaches(m.ChannelID) {
			out = append(out, id)
		}
	}
	return out, nil
}

// Queued is a message that waits for its vector: when it was queued, its
// channel, author and the author's kind, and the version of its current
// text, 0 for a message without text.
type Queued struct {
	MessageID  uuid.UUID
	QueuedAt   time.Time
	ChannelID  uuid.UUID
	Direct     bool
	AuthorID   uuid.UUID
	AuthorKind identity.Kind
	Version    int
}

// Pair names a channel and an author whose queued messages a pass skips:
// their payer refused or their call failed.
type Pair struct {
	ChannelID, AuthorID uuid.UUID
}

// Embedding is the vector of a message's text of one version, by a
// model, for the queued message it answers.
type Embedding struct {
	Queued Queued
	Model  string
	Vector []float32
}

// QueuedEmbeddings lists the newest messages waiting for a vector, at
// most limit, but those of the skipped pairs, for the work role that
// embeds them (assistant.Workspace). It checks no caller.
func (s *Service) QueuedEmbeddings(ctx context.Context, skip []Pair, limit int) ([]Queued, error) {
	queued, err := s.store.QueuedEmbeddings(ctx, skip, limit)
	if err != nil || len(queued) == 0 || s.k.Accounts() == nil {
		return queued, err
	}
	authors := make([]uuid.UUID, len(queued))
	for i, q := range queued {
		authors[i] = q.AuthorID
	}
	kinds, err := s.k.Accounts().Kinds(ctx, authors)
	if err != nil {
		return nil, err
	}
	for i := range queued {
		queued[i].AuthorKind = kinds[queued[i].AuthorID]
	}
	return queued, nil
}

// DropQueued takes messages that need no vector off the queue (no text),
// unless they were queued again after they were read. It checks no
// caller.
func (s *Service) DropQueued(ctx context.Context, queued []Queued) error {
	if len(queued) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(queued))
	before := queued[0].QueuedAt
	for i, q := range queued {
		ids[i] = q.MessageID
		if q.QueuedAt.Before(before) {
			before = q.QueuedAt
		}
	}
	return s.store.DropQueued(ctx, ids, before)
}

// SaveEmbeddings stores vectors the work role made from texts it read
// through Bodies: each only while its model is current, the
// organization's ("provider/model", read just before; "" while the search
// is off), its version still the message's current text, the message not
// deleted and its channel not encrypted; the store refuses any other, and
// one of another model stays queued. It checks no caller.
func (s *Service) SaveEmbeddings(ctx context.Context, es []Embedding, current string) error {
	at := s.k.Now()
	for _, e := range es {
		if _, err := s.store.SaveEmbedding(ctx, e, current, at); err != nil {
			return err
		}
	}
	return nil
}

// ResetEmbeddings drops every vector and queues every message that could
// have one: the organization's model changed or the search was turned
// off, so no vector of an earlier model stays. It checks no caller; the
// billing service, which keeps the model, calls it.
func (s *Service) ResetEmbeddings(ctx context.Context) error {
	return s.store.ResetEmbeddings(ctx, s.k.Now())
}

// WorkspaceSearch is the workspace search by meaning, a core port a
// module implements (docs/adr/0018-feature-modules.md): the assistant
// module embeds the question. chat's HTTP adapter answers
// searchWorkspace with it (SearchByMeaning).
type WorkspaceSearch interface {
	SearchWorkspace(ctx context.Context, q string, limit int) (WorkspacePage, error)
}

// noWorkspaceSearch is the search without a module that answers it.
type noWorkspaceSearch struct{}

func (noWorkspaceSearch) SearchWorkspace(context.Context, string, int) (WorkspacePage, error) {
	return WorkspacePage{}, chat.ErrNotFound
}

// SetWorkspaceSearch makes the service answer the search by meaning with
// ws. internal/app calls it from its table of core ports, before the role
// serves.
func (s *Service) SetWorkspaceSearch(ws WorkspaceSearch) { s.meaning = ws }

// SearchByMeaning is the workspace search of the API (searchWorkspace):
// the module's that implements WorkspaceSearch, not found without one.
func (s *Service) SearchByMeaning(ctx context.Context, q string, limit int) (WorkspacePage, error) {
	return s.meaning.SearchWorkspace(ctx, q, limit)
}

// WorkspacePage is a page of the workspace search through the API, and
// whether the question's vector took part; Problem says why not.
type WorkspacePage struct {
	SearchPage
	ByMeaning bool
	Problem   chat.AnswerProblem
}
