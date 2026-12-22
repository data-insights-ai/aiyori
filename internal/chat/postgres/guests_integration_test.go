// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// guestWorld is Ada, a member, and Gus, a guest, on PostgreSQL: #general
// is public without Gus, #lobby public with him, #project private with
// both. Each holds a message about the launch with its vector.
type guestWorld struct {
	*embeddings
	gus                    uuid.UUID
	asGus                  context.Context
	lobby, project         uuid.UUID
	inGeneral, inLobby, in uuid.UUID
}

func newGuestWorld(t *testing.T) *guestWorld {
	t.Helper()
	e := newEmbeddings(t)
	w := &guestWorld{embeddings: e, gus: uuid.NewV7()}
	w.asGus = identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.gus, Role: identity.RoleGuest, SessionID: uuid.NewV7()})
	lobby, _ := e.service.CreateChannel(e.asAda, channels.NewChannel{Name: "lobby", Kind: chat.KindPublic})
	project, _ := e.service.CreateChannel(e.asAda, channels.NewChannel{Name: "project", Kind: chat.KindPrivate})
	w.lobby, w.project = lobby.ID, project.ID
	for _, c := range []uuid.UUID{w.lobby, w.project} {
		if err := e.app.InsertMember(t.Context(), chat.Member{ChannelID: c, UserID: w.gus, Role: chat.RoleMember}); err != nil {
			t.Fatal(err)
		}
	}
	w.inGeneral, w.inLobby, w.in = e.public, e.post(w.lobby, "we ship the lobby on Friday"), e.post(w.project, "we ship the project on Friday")
	vectors := map[uuid.UUID][]float32{w.inLobby: {1, 0, 0}, w.in: {1, 0, 0}}
	embedQueued(t, e.work, e.works, func(id uuid.UUID) []float32 { return vectors[id] })
	return w
}

func ids[T any](items []T, id func(T) uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(items))
	for i, item := range items {
		out[i] = id(item)
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out
}

func sorted(in ...uuid.UUID) []uuid.UUID {
	return slices.SortedFunc(slices.Values(in), uuid.UUID.Compare)
}

// Every query that lets everyone read public channels takes public_reads,
// false for a guest reader (docs/explanation/guests.md): it reads the channels it is in, the
// public #lobby among them, and not #general.
func TestAGuestReaderReadsNoPublicChannelAgainstPostgreSQL(t *testing.T) {
	w := newGuestWorld(t)
	ctx := t.Context()
	all := []uuid.UUID{w.general, w.lobby, w.project}
	view := func(c chat.ChannelView) uuid.UUID { return c.ID }
	if got, err := w.app.ReadableChannels(ctx, w.gus, all, false); err != nil || !slices.Equal(ids(got, view), sorted(w.lobby, w.project)) {
		t.Errorf("ReadableChannels as a guest: %v, %v", ids(got, view), err)
	}
	if got, _ := w.app.ReadableChannels(ctx, w.gus, all, true); len(got) != 3 {
		t.Errorf("ReadableChannels as a member: %v", ids(got, view))
	}
	got, err := w.app.ChannelsOfUser(ctx, channels.Memberships{User: w.ada, ReadableBy: &w.gus, Limit: 100})
	if err != nil || !slices.Equal(ids(got, view), sorted(w.lobby, w.project)) {
		t.Errorf("Ada's channels readable by the guest: %v, %v", ids(got, view), err)
	}
	listed := func(c channels.ListedChannel) uuid.UUID { return c.ID }
	directory, err := w.app.Directory(ctx, channels.DirectoryListing{Caller: w.gus, Sort: channels.SortByName, Limit: 10})
	if err != nil || !slices.Equal(ids(directory, listed), []uuid.UUID{w.lobby, w.project}) {
		t.Errorf("the directory of a guest: %v, %v; want only its channels", ids(directory, listed), err)
	}
	// A member lists every public channel and the private ones it is in:
	// #project and the setup's #secret are Ada's.
	members, _ := w.app.Directory(ctx, channels.DirectoryListing{Caller: w.ada, Sort: channels.SortByName, Limit: 10, PublicReads: true})
	if len(members) != 4 || !slices.Contains(ids(members, listed), w.project) {
		t.Errorf("the directory of a member: %v", ids(members, listed))
	}
	if err := w.app.FollowThread(ctx, w.inGeneral, w.gus, uuid.UUID{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.Post(w.asAda, w.general, chat.NewMessage{Markdown: "a reply", ThreadRootID: w.inGeneral}); err != nil {
		t.Fatal(err)
	}
	if got, err := w.app.ThreadsOfUser(ctx, reading.ThreadsQuery{UserID: w.gus, PublicReads: false, Before: uuid.Max(), Limit: 10}); err != nil || len(got) != 0 {
		t.Errorf("a followed thread in #general: %+v, %v", got, err)
	}
	if got, _ := w.app.ThreadsOfUser(ctx, reading.ThreadsQuery{UserID: w.gus, PublicReads: true, Before: uuid.Max(), Limit: 10}); len(got) != 1 {
		t.Errorf("the same thread for a member: %+v", got)
	}
	hit := func(h search.SearchHit) uuid.UUID { return h.ID }
	for _, words := range [][]string{{"ship"}, nil} {
		got, err := w.app.Search(ctx, search.SearchParams{Words: words, UserID: w.gus, Limit: 50})
		if err != nil || slices.Contains(ids(got, hit), w.inGeneral) || !slices.Contains(ids(got, hit), w.inLobby) {
			t.Errorf("search %v as a guest: %v, %v", words, ids(got, hit), err)
		}
	}
	found, _ := w.service.SearchWorkspace(w.asGus, search.WorkspaceQuery{Q: "ship", Vector: []float32{1, 0, 0}, Model: embedModel})
	if slices.ContainsFunc(found.Items, func(r search.SearchResult) bool { return r.ID == w.inGeneral }) {
		t.Errorf("the guest's workspace search found #general")
	}
}

// An audience with a guest reads no public channel it is not entirely in:
// an answer in #project, where Gus is, finds and cites nothing of
// #general. An answer in public #lobby, which people outside it read too,
// reads no private channel either, not even #project.
func TestAnAudienceWithAGuestReadsNoPublicChannelAgainstPostgreSQL(t *testing.T) {
	w := newGuestWorld(t)
	audience := search.Audience{IDs: []uuid.UUID{w.ada, w.gus}}
	hit := func(h search.SearchHit) uuid.UUID { return h.ID }
	byWords, byMeaning, err := w.app.SearchWorkspace(t.Context(), search.WorkspaceParams{
		Words: []string{"ship"}, Limit: 50, Audience: audience, Vector: []float32{1, 0, 0}, Model: embedModel,
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, hits := range map[string][]search.SearchHit{"words": byWords, "meaning": byMeaning} {
		if got := ids(hits, hit); slices.Contains(got, w.inGeneral) || !slices.Equal(got, sorted(w.inLobby, w.in)) {
			t.Errorf("by %s: %v", name, got)
		}
	}
	cited, err := w.app.CitableMessages(t.Context(), audience, []uuid.UUID{w.inGeneral, w.inLobby, w.in})
	if err != nil || !slices.Equal(sorted(cited...), sorted(w.inLobby, w.in)) {
		t.Errorf("citable %v, %v", cited, err)
	}
	for within, want := range map[uuid.UUID][]uuid.UUID{w.project: sorted(w.inLobby, w.in), w.lobby: {w.inLobby}} {
		cited, err := w.withGuests().Citable(w.asAda, within, []uuid.UUID{w.inGeneral, w.inLobby, w.in})
		if err != nil || !slices.Equal(sorted(cited...), want) {
			t.Errorf("citable within %s: %v, %v; want %v", within, cited, err, want)
		}
	}
}

// withGuests is the search on the app login's store with Gus a guest, as
// identity tells chat.
func (w *guestWorld) withGuests() *search.Service {
	accounts := chattest.WithGuests{Accounts: chattest.Accounts{w.ada: true, w.gus: true}, Of: map[uuid.UUID]bool{w.gus: true}}
	return search.New(chat.NewService(w.app, accounts, membackend.New()), w.app)
}
