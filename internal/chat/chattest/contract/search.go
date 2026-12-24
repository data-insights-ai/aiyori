// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// searchCases are what a search.Store finds by words, and for whom.
var searchCases = cases{
	{"words find what the reader reads, newest first, filtered and paged", wordSearch},
	{"channels are found by name; citable messages are those the audience reads", searchLookups},
}

// searchWorkCases are what a search.Store keeps of vectors, which only
// the work role writes.
var searchWorkCases = workCases{
	{"texts are queued, embedded while current, dropped and queued again", embeddingQueue},
	{"the workspace search finds by words and by meaning for the audience", workspaceSearch},
}

// workCases are a part's contract on both logins of one database.
type workCases []struct {
	name string
	run  func(t *testing.T, s Stores)
}

// write stores a message by author with its text at minute.
func write(t *testing.T, s Store, channelID, author uuid.UUID, text string, minute int) chat.Message {
	t.Helper()
	m := post(t, s, channelID, author, uuid.UUID{}, minute)
	if err := s.InsertVersion(t.Context(), chat.Version{MessageID: m.ID, Number: 1, Markdown: text, CreatedAt: at(minute)}); err != nil {
		t.Fatal(err)
	}
	return m
}

// searchWorld is ada's public and private channel, one bob is not in,
// and an encrypted one, each with a message about the launch.
type searchWorld struct {
	ada, bob                            uuid.UUID
	public, private, encrypted          chat.Channel
	launch, plan, secret, sealed, reply chat.Message
}

func newSearchWorld(t *testing.T, s Store) searchWorld {
	w := searchWorld{ada: uuid.NewV7(), bob: uuid.NewV7()}
	w.public, w.private = channel(t, s, chat.KindPublic, "general", w.ada, 1), channel(t, s, chat.KindPrivate, "team", w.ada, 1)
	sealed := chat.Channel{ID: uuid.NewV7(), Kind: chat.KindPrivate, Name: "sealed", Encrypted: true, CreatedBy: w.ada, CreatedAt: at(1)}
	if err := s.InsertChannel(t.Context(), sealed); err != nil {
		t.Fatal(err)
	}
	join(t, s, sealed.ID, w.ada, chat.RoleOwner, 1)
	w.encrypted = sealed
	w.launch = write(t, s, w.public.ID, w.ada, "the launch is on Friday", 2)
	w.plan = write(t, s, w.public.ID, w.bob, "launch plan with the launch list", 3)
	w.secret = write(t, s, w.private.ID, w.ada, "a secret launch", 4)
	w.sealed = write(t, s, sealed.ID, w.ada, "a sealed launch", 5)
	w.reply = post(t, s, w.public.ID, w.bob, w.launch.ID, 6)
	if err := s.InsertVersion(t.Context(), chat.Version{MessageID: w.reply.ID, Number: 1, Markdown: "the launch moved", CreatedAt: at(6)}); err != nil {
		t.Fatal(err)
	}
	return w
}

func wordSearch(t *testing.T, s Store) {
	ctx, w := t.Context(), newSearchWorld(t, s)
	find := func(p search.SearchParams) []uuid.UUID {
		t.Helper()
		if p.Limit == 0 {
			p.Limit = 10
		}
		return messageIDs(hitMessages(must(s.Search(ctx, p))(t)))
	}
	launch := search.SearchParams{Words: []string{"launch"}, UserID: w.ada, PublicReads: true}
	if got := find(launch); !slices.Equal(got, []uuid.UUID{w.reply.ID, w.secret.ID, w.plan.ID, w.launch.ID}) {
		t.Errorf("ada's hits, newest first, none encrypted: %v", got)
	}
	asBob := launch
	asBob.UserID = w.bob
	if got := find(asBob); !slices.Equal(got, []uuid.UUID{w.reply.ID, w.plan.ID, w.launch.ID}) {
		t.Errorf("bob's hits, without the private channel: %v", got)
	}
	asBob.PublicReads = false
	if got := find(asBob); len(got) != 0 {
		t.Errorf("bob as a guest in no channel: %v", got)
	}
	for _, c := range []struct {
		name   string
		change func(*search.SearchParams)
		want   []uuid.UUID
	}{
		{"in general", func(p *search.SearchParams) { p.ChannelIDs = []uuid.UUID{w.public.ID} }, []uuid.UUID{w.reply.ID, w.plan.ID, w.launch.ID}},
		{"by bob", func(p *search.SearchParams) { p.AuthorIDs = []uuid.UUID{w.bob} }, []uuid.UUID{w.reply.ID, w.plan.ID}},
		{"from minute 3 to 4", func(p *search.SearchParams) { p.Since, p.Until = at(3), at(4).Add(time.Second) }, []uuid.UUID{w.secret.ID, w.plan.ID}},
		{"in threads, their first messages too", func(p *search.SearchParams) { p.InThread = true }, []uuid.UUID{w.reply.ID, w.launch.ID}},
		{"both words", func(p *search.SearchParams) { p.Words = []string{"launch", "friday"} }, []uuid.UUID{w.launch.ID}},
		{"after the secret one", func(p *search.SearchParams) { p.After = search.SearchCursor{ID: w.secret.ID} }, []uuid.UUID{w.plan.ID, w.launch.ID}},
		{"no words, every message read", func(p *search.SearchParams) { p.Words, p.ChannelIDs = nil, []uuid.UUID{w.private.ID} }, []uuid.UUID{w.secret.ID}},
	} {
		p := launch
		c.change(&p)
		if got := find(p); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	file := upload(t, s, w.public.ID, w.ada, "a.txt", "text/plain", 1, 7)
	attach(t, s, file, w.plan.ID)
	withFile := launch
	withFile.HasFile = true
	if got := find(withFile); !slices.Equal(got, []uuid.UUID{w.plan.ID}) {
		t.Errorf("with a file: %v", got)
	}
	ranked := launch
	ranked.ByRank, ranked.Limit = true, 10
	hits := must(s.Search(ctx, ranked))(t)
	if len(hits) != 4 || hits[0].ID != w.plan.ID || hits[0].Rank <= hits[1].Rank {
		t.Errorf("by rank, the message with the word twice first: %+v", hits)
	}
}

func searchLookups(t *testing.T, s Store) {
	ctx, w := t.Context(), newSearchWorld(t, s)
	if got := must(s.ChannelIDsByName(ctx, []string{"team", "general", "nowhere"}))(t); !sameSet(got, []uuid.UUID{w.public.ID, w.private.ID}) {
		t.Errorf("by name: %v", got)
	}
	ids := []uuid.UUID{w.launch.ID, w.secret.ID, w.sealed.ID}
	for _, c := range []struct {
		name     string
		audience search.Audience
		want     []uuid.UUID
	}{
		{"ada", search.Audience{IDs: []uuid.UUID{w.ada}, PublicReads: true}, []uuid.UUID{w.launch.ID, w.secret.ID}},
		{"ada and bob", search.Audience{IDs: []uuid.UUID{w.ada, w.bob}, PublicReads: true}, []uuid.UUID{w.launch.ID}},
		{"anyone", search.Audience{IDs: []uuid.UUID{w.ada}, PublicOnly: true, PublicReads: true}, []uuid.UUID{w.launch.ID}},
		{"bob as a guest", search.Audience{IDs: []uuid.UUID{w.bob}}, nil},
		{"nobody", search.Audience{PublicReads: true}, nil},
	} {
		if got := must(s.CitableMessages(ctx, c.audience, ids))(t); !sameSet(got, c.want) {
			t.Errorf("%s cites %v, want %v", c.name, got, c.want)
		}
		var channels []uuid.UUID
		for _, m := range []chat.Message{w.launch, w.secret} {
			if slices.Contains(c.want, m.ID) {
				channels = append(channels, m.ChannelID)
			}
		}
		if got := must(s.AudienceChannels(ctx, c.audience, nil))(t); !sameSet(got, channels) {
			t.Errorf("%s reads %v, want %v", c.name, got, channels)
		}
	}
	ada := search.Audience{IDs: []uuid.UUID{w.ada}, PublicReads: true}
	if got := must(s.AudienceChannels(ctx, ada, []uuid.UUID{w.private.ID, w.encrypted.ID}))(t); !slices.Equal(got, []uuid.UUID{w.private.ID}) {
		t.Errorf("ada reads of a private and an encrypted channel %v, want the private one", got)
	}
}

func hitMessages(hits []search.SearchHit) []chat.Message {
	out := make([]chat.Message, len(hits))
	for i, h := range hits {
		out[i] = h.Message
	}
	return out
}

const embedModel = "fake/embed"

// embed stores the vector of each queued message vectors names, as the
// work role does.
func embed(t *testing.T, s Stores, vectors map[uuid.UUID][]float32) {
	t.Helper()
	for _, q := range must(s.Work.QueuedEmbeddings(t.Context(), nil, 100))(t) {
		if v, ok := vectors[q.MessageID]; ok {
			if stored := must(s.Work.SaveEmbedding(t.Context(), search.Embedding{Queued: q, Model: embedModel, Vector: v}, embedModel, at(30)))(t); !stored {
				t.Fatalf("the vector of %v was not stored", q.MessageID)
			}
		}
	}
}

func embeddingQueue(t *testing.T, s Stores) {
	ctx, w := t.Context(), newSearchWorld(t, s.API)
	blank := post(t, s.API, w.public.ID, w.ada, uuid.UUID{}, 7)
	queued := must(s.Work.QueuedEmbeddings(ctx, nil, 10))(t)
	if got := queuedIDs(queued); !sameSet(got, []uuid.UUID{w.launch.ID, w.plan.ID, w.secret.ID, w.reply.ID}) {
		t.Fatalf("queued, none encrypted or without text: %v", got)
	}
	for _, q := range queued {
		if q.Version != 1 || q.Direct || q.ChannelID == (uuid.UUID{}) || q.MessageID == w.plan.ID && q.AuthorID != w.bob {
			t.Errorf("queued: %+v", q)
		}
	}
	skipped := must(s.Work.QueuedEmbeddings(ctx, []search.Pair{{ChannelID: w.public.ID, AuthorID: w.bob}}, 10))(t)
	if got := queuedIDs(skipped); !sameSet(got, []uuid.UUID{w.launch.ID, w.secret.ID}) {
		t.Errorf("without bob's in general: %v", got)
	}
	byID := map[uuid.UUID]search.Queued{}
	for _, q := range queued {
		byID[q.MessageID] = q
	}
	stored := must(s.Work.SaveEmbedding(ctx, search.Embedding{Queued: byID[w.launch.ID], Model: "old/model", Vector: []float32{1, 0, 0}}, embedModel, at(30)))(t)
	if stored {
		t.Error("a vector of another model is stored")
	}
	embed(t, s, map[uuid.UUID][]float32{w.launch.ID: {1, 0, 0}})
	if got := must(s.API.EmbeddingsOf(ctx, []uuid.UUID{w.launch.ID, w.plan.ID}))(t); len(got) != 1 || got[w.launch.ID].Model != embedModel {
		t.Errorf("embedded: %+v", got)
	}
	if err := s.API.InsertVersion(ctx, chat.Version{MessageID: w.plan.ID, Number: 2, Markdown: "the launch plan, edited", CreatedAt: at(31)}); err != nil {
		t.Fatal(err)
	}
	stored = must(s.Work.SaveEmbedding(ctx, search.Embedding{Queued: byID[w.plan.ID], Model: embedModel, Vector: []float32{0, 1, 0}}, embedModel, at(32)))(t)
	if stored {
		t.Error("the vector of an old text is stored")
	}
	if got := queuedIDs(must(s.Work.QueuedEmbeddings(ctx, nil, 10))(t)); !sameSet(got, []uuid.UUID{w.plan.ID, w.secret.ID, w.reply.ID}) {
		t.Errorf("queued after the embedding and the edit: %v", got)
	}
	resetQueue(t, s, w, blank)
}

// resetQueue goes on with the search world after the embedding and the
// edit: a reset queues every message, blank's without text too.
func resetQueue(t *testing.T, s Stores, w searchWorld, blank chat.Message) {
	ctx := t.Context()
	if err := s.API.ResetEmbeddings(ctx, at(40)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.API.EmbeddingsOf(ctx, []uuid.UUID{w.launch.ID}))(t); len(got) != 0 {
		t.Errorf("vectors after the reset: %+v", got)
	}
	afterReset := must(s.Work.QueuedEmbeddings(ctx, nil, 10))(t)
	if got := queuedIDs(afterReset); !sameSet(got, []uuid.UUID{w.launch.ID, w.plan.ID, w.secret.ID, w.reply.ID, blank.ID}) {
		t.Errorf("queued after the reset, the one without text too: %v", got)
	}
	dropBlanks(t, s, w, blank)
}

// dropBlanks: messages without text leave the queue together, each as it was
// read, whenever it was queued; one queued again since stays.
func dropBlanks(t *testing.T, s Stores, w searchWorld, first chat.Message) {
	ctx := t.Context()
	second := post(t, s.API, w.public.ID, w.ada, uuid.UUID{}, 8)
	if err := s.API.ResetEmbeddings(ctx, at(41)); err != nil {
		t.Fatal(err)
	}
	blanks := func() []search.Queued {
		return slices.DeleteFunc(must(s.Work.QueuedEmbeddings(ctx, nil, 10))(t), func(q search.Queued) bool {
			return q.MessageID != first.ID && q.MessageID != second.ID
		})
	}
	read := blanks()
	if len(read) != 2 {
		t.Fatalf("queued without text: %+v", read)
	}
	// As if the second had been queued before this pass read it again: its
	// entry is newer than what was read.
	stale := slices.Clone(read)
	for i := range stale {
		if stale[i].MessageID == second.ID {
			stale[i].QueuedAt = stale[i].QueuedAt.Add(-time.Minute)
		}
	}
	if err := s.Work.DropQueued(ctx, stale); err != nil {
		t.Fatal(err)
	}
	left := blanks()
	if len(left) != 1 || left[0].MessageID != second.ID {
		t.Fatalf("after dropping one as read and one read before it was queued again: %+v", left)
	}
	if err := s.Work.DropQueued(ctx, left); err != nil {
		t.Fatal(err)
	}
	if got := blanks(); len(got) != 0 {
		t.Errorf("the ones without text, dropped: %+v", got)
	}
}

func workspaceSearch(t *testing.T, s Stores) {
	ctx, w := t.Context(), newSearchWorld(t, s.API)
	embed(t, s, map[uuid.UUID][]float32{w.launch.ID: {1, 0, 0}, w.plan.ID: {0.6, 0.8, 0}, w.secret.ID: {1, 0, 0}, w.reply.ID: {0, 0, 1}})
	p := search.WorkspaceParams{
		Words: []string{"friday"}, Limit: 10,
		Audience: search.Audience{IDs: []uuid.UUID{w.ada, w.bob}, PublicReads: true},
		Vector:   []float32{1, 0, 0}, Model: embedModel,
	}
	byWords, byMeaning, err := s.API.SearchWorkspace(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if got := messageIDs(hitMessages(byWords)); !slices.Equal(got, []uuid.UUID{w.launch.ID}) {
		t.Errorf("by words: %v", got)
	}
	if got := messageIDs(hitMessages(byMeaning)); !slices.Equal(got, []uuid.UUID{w.launch.ID, w.plan.ID, w.reply.ID}) {
		t.Errorf("by meaning, nearest first, without the private one: %v", got)
	} else if byMeaning[0].Rank < 0.99 || byMeaning[1].Rank < 0.59 || byMeaning[1].Rank > 0.61 {
		t.Errorf("ranks, 1 minus the cosine distance: %+v", byMeaning)
	}
	p.Vector = nil
	if _, byMeaning := mustTwo(s.API.SearchWorkspace(ctx, p))(t); len(byMeaning) != 0 {
		t.Errorf("by meaning without a vector: %v", byMeaning)
	}
	p.Vector, p.Model = []float32{1, 0, 0}, "other/model"
	if _, byMeaning := mustTwo(s.API.SearchWorkspace(ctx, p))(t); len(byMeaning) != 0 {
		t.Errorf("by meaning with another model: %v", byMeaning)
	}
}

// mustTwo returns a and b, failing the test on err.
func mustTwo[A, B any](a A, b B, err error) func(t *testing.T) (A, B) {
	return func(t *testing.T) (A, B) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return a, b
	}
}

func queuedIDs(qs []search.Queued) []uuid.UUID {
	out := make([]uuid.UUID, len(qs))
	for i, q := range qs {
		out[i] = q.MessageID
	}
	return out
}
