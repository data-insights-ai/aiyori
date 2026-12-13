// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

const embedModel = "fake/fake-embed"

// embedQueued embeds every queued message as the work login does, with
// the vector of vectorOf.
func embedQueued(t *testing.T, work *postgres.Store, works withSearch, vectorOf func(uuid.UUID) []float32) []search.Queued {
	t.Helper()
	queued, err := works.QueuedEmbeddings(t.Context(), nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range queued {
		if q.Version == 0 {
			continue
		}
		_, err := work.SaveEmbedding(t.Context(), search.Embedding{Queued: q, Model: embedModel, Vector: vectorOf(q.MessageID)}, embedModel, time.Now())
		if err != nil {
			t.Fatal(err)
		}
	}
	return queued
}

// chat's core and parts under names of their own, so withSearch can
// embed them side by side.
type (
	chatCore     = chat.Service
	searchPart   = search.Service
	channelsPart = channels.Service
	messagesPart = messages.Service
)

// withSearch is chat with its search, channels and messages.
type withSearch struct {
	*chatCore
	*searchPart
	*channelsPart
	*messagesPart
}

// embeddings is a database with three messages embedded: public in
// #general, hidden in Ada's private #secret, edited in #general; the
// app's and the work login's store and service on it.
type embeddings struct {
	t                      *testing.T
	pool                   *pgxbackend.Pool
	app, work              *postgres.Store
	service, works         withSearch
	ada                    uuid.UUID
	asAda, asBob           context.Context
	general                uuid.UUID
	public, hidden, edited uuid.UUID
}

func newEmbeddings(t *testing.T) *embeddings {
	t.Helper()
	pool, name := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	accounts := chattest.Accounts{ada: true, bob: true}
	newService := func(p *pgxbackend.Pool) (*postgres.Store, withSearch) {
		store := postgres.NewStore(p, outbox.NewWriter(outbox.Table(p), nil))
		chats := chat.NewService(store, accounts, membackend.New())
		return store, withSearch{chats, search.New(chats, store), channels.New(chats, store), messages.New(chats, store)}
	}
	e := &embeddings{t: t, pool: pool, ada: ada}
	e.app, e.service = newService(pool)
	e.work, e.works = newService(testdb.Pool(t, name, "aiyori_work"))
	e.asAda = identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	e.asBob = identity.WithPrincipal(t.Context(), identity.Principal{UserID: bob, Role: identity.RoleAdmin})
	general, _ := e.service.CreateChannel(e.asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	secret, _ := e.service.CreateChannel(e.asAda, channels.NewChannel{Name: "secret", Kind: chat.KindPrivate})
	e.general = general.ID
	e.public, e.hidden, e.edited = e.post(general.ID, "we ship on Friday"), e.post(secret.ID, "the launch moves"), e.post(general.ID, "holiday plans")
	vectors := map[uuid.UUID][]float32{e.public: {1, 0, 0}, e.hidden: {0.9, 0.1, 0}, e.edited: {0, 1, 0}}
	if got := embedQueued(t, e.work, e.works, func(id uuid.UUID) []float32 { return vectors[id] }); len(got) != 3 {
		t.Fatalf("queued %+v", got)
	}
	return e
}

func (e *embeddings) post(c uuid.UUID, text string) uuid.UUID {
	e.t.Helper()
	m, err := e.service.Post(e.asAda, c, chat.NewMessage{Markdown: text})
	if err != nil {
		e.t.Fatal(err)
	}
	return m.ID
}

func (e *embeddings) search(ctx context.Context) []uuid.UUID {
	e.t.Helper()
	page, err := e.service.SearchWorkspace(ctx, search.WorkspaceQuery{Q: "release", Vector: []float32{1, 0, 0}, Model: embedModel})
	if err != nil {
		e.t.Fatal(err)
	}
	out := make([]uuid.UUID, len(page.Items))
	for i, r := range page.Items {
		out[i] = r.ID
	}
	return out
}

// The search and the citations read for an audience as the app login.
func TestWorkspaceSearchAgainstPostgreSQL(t *testing.T) {
	e := newEmbeddings(t)
	if again, _ := e.works.QueuedEmbeddings(t.Context(), nil, 10); len(again) != 0 {
		t.Errorf("still queued after embedding: %+v", again)
	}
	if got := e.search(e.asBob); slices.Contains(got, e.hidden) || len(got) == 0 || got[0] != e.public {
		t.Errorf("bob, an admin outside #secret, found %v", got)
	}
	if got := e.search(e.asAda); !slices.Contains(got, e.hidden) {
		t.Errorf("ada found %v", got)
	}
	if cited, err := e.service.Citable(e.asBob, uuid.UUID{}, []uuid.UUID{e.public, e.hidden}); err != nil || !slices.Equal(cited, []uuid.UUID{e.public}) {
		t.Errorf("bob may cite %v, %v", cited, err)
	}
	// Ada reads #secret, but an answer in public #general is read by anyone.
	if cited, err := e.service.Citable(e.asAda, e.general, []uuid.UUID{e.public, e.hidden}); err != nil || !slices.Equal(cited, []uuid.UUID{e.public}) {
		t.Errorf("citable in #general %v, %v", cited, err)
	}
}

// The vectors as the triggers keep them: written by the work login only
// for a message's current text, gone with an edit, a deletion or a reset,
// never for an encrypted channel.
func TestEmbeddingsFollowTheirTextAgainstPostgreSQL(t *testing.T) {
	e := newEmbeddings(t)
	if _, err := e.service.Edit(e.asAda, e.edited, new("vacation plans")); err != nil {
		t.Fatal(err)
	}
	if err := e.service.Delete(e.asAda, e.public); err != nil {
		t.Fatal(err)
	}
	have, err := e.app.EmbeddingsOf(t.Context(), []uuid.UUID{e.public, e.hidden, e.edited})
	if _, ok := have[e.hidden]; err != nil || len(have) != 1 || !ok {
		t.Errorf("vectors after an edit and a deletion: %v, %v", have, err)
	}
	if queued, _ := e.works.QueuedEmbeddings(t.Context(), nil, 10); len(queued) != 1 || queued[0].MessageID != e.edited || queued[0].Version != 2 {
		t.Errorf("queued after the edit: %+v", queued)
	}
	if got := e.search(e.asAda); slices.Contains(got, e.public) {
		t.Errorf("a deleted message was found: %v", got)
	}
	// A vector of a text that changed meanwhile is refused.
	stale := search.Embedding{Queued: search.Queued{MessageID: e.edited, Version: 1}, Model: embedModel, Vector: []float32{0, 1, 0}}
	if saved, err := e.work.SaveEmbedding(t.Context(), stale, embedModel, time.Now()); err != nil || saved {
		t.Errorf("a stale vector saved: %v, %v", saved, err)
	}
	// So is one of a model that is no longer current, and the message stays
	// queued for the new one.
	older := search.Embedding{Queued: search.Queued{MessageID: e.edited, Version: 2, QueuedAt: time.Now()}, Model: embedModel, Vector: []float32{0, 1, 0}}
	if saved, err := e.work.SaveEmbedding(t.Context(), older, "fake/other", time.Now()); err != nil || saved {
		t.Errorf("a vector of another model saved: %v, %v", saved, err)
	}
	if queued, _ := e.works.QueuedEmbeddings(t.Context(), nil, 10); len(queued) != 1 {
		t.Errorf("the message left the queue: %+v", queued)
	}
	encryptedNeverEmbedded(t, e.pool, e.work, e.ada)
	_, err = e.pool.Pool().Exec(t.Context(), `INSERT INTO chat.message_embeddings (message_id, version, model, embedding, embedded_at)
		VALUES ($1, 1, 'x/y', '[1,0,0]', now())`, e.hidden)
	if err == nil {
		t.Error("the app login wrote a vector")
	}
	if err := e.service.ResetEmbeddings(t.Context()); err != nil {
		t.Fatal(err)
	}
	if have, _ := e.app.EmbeddingsOf(t.Context(), []uuid.UUID{e.hidden}); len(have) != 0 {
		t.Errorf("a reset kept %v", have)
	}
	if queued, _ := e.works.QueuedEmbeddings(t.Context(), nil, 10); len(queued) != 2 {
		t.Errorf("queued after a reset: %+v", queued)
	}
}

// An encrypted channel's message is never queued, and a vector for it is
// refused.
func encryptedNeverEmbedded(t *testing.T, pool *pgxbackend.Pool, work *postgres.Store, author uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	channel, message := uuid.NewV7(), uuid.NewV7()
	for _, s := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO chat.channels (id, kind, name, encrypted, created_by, created_at) VALUES ($1, 'public', 'vault', true, $2, now())`, []any{channel, author}},
		{`INSERT INTO chat.messages (id, channel_id, author_id, created_at) VALUES ($1, $2, $3, now())`, []any{message, channel, author}},
		{`INSERT INTO chat.message_versions (message_id, version, markdown, created_at) VALUES ($1, 1, 'ciphertext', now())`, []any{message}},
	} {
		if _, err := pool.Pool().Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	queued, err := work.QueuedEmbeddings(ctx, nil, 100)
	if err != nil || slices.ContainsFunc(queued, func(q search.Queued) bool { return q.MessageID == message }) {
		t.Errorf("an encrypted message was queued: %v", err)
	}
	e := search.Embedding{Queued: search.Queued{MessageID: message, Version: 1}, Model: embedModel, Vector: []float32{1, 0, 0}}
	if saved, err := work.SaveEmbedding(ctx, e, embedModel, time.Now()); err != nil || saved {
		t.Errorf("a vector of an encrypted message saved: %v, %v", saved, err)
	}
}
