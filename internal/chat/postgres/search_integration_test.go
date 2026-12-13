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

func hitIDs(t *testing.T, service *search.Service, ctx context.Context, q string) []uuid.UUID {
	t.Helper()
	page, err := service.Search(ctx, q, search.Relevance, "", 0)
	if err != nil {
		t.Fatalf("search %q: %v", q, err)
	}
	out := make([]uuid.UUID, len(page.Items))
	for i, r := range page.Items {
		out[i] = r.ID
	}
	return out
}

// The index, its language configuration and the access rules of the
// queries, as the app login.
func TestSearchAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	clock := chat.WithClock(func() time.Time { now = now.Add(time.Hour); return now })
	chats := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New(), clock)
	names := search.WithNames(chattest.Names{ada: "Ada Lovelace", bob: "Bob"})
	service := withSearch{chats, search.New(chats, store, names), channels.New(chats, store), messages.New(chats, store)}
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleAdmin})

	general, _ := service.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	secret, _ := service.CreateChannel(asAda, channels.NewChannel{Name: "secret", Kind: chat.KindPrivate})
	post := func(c uuid.UUID, text string) chat.MessageView {
		m, err := service.Post(asAda, c, chat.NewMessage{Markdown: text})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	deploy := post(general.ID, "Die Überprüfung des Deployments, see https://example.org/ops and e-mail.")
	twice := post(general.ID, "deploy, deploy, deploy")
	hidden := post(secret.ID, "deploy the secret")
	edited := post(general.ID, "old words")
	if _, err := service.Edit(asAda, edited.ID, new("new words")); err != nil {
		t.Fatal(err)
	}
	gone := post(general.ID, "deploy gone")
	if err := service.Delete(asAda, gone.ID); err != nil {
		t.Fatal(err)
	}

	for q, want := range map[string][]uuid.UUID{
		"deploy":                         {twice.ID, hidden.ID, deploy.ID},
		"uberprufung":                    {deploy.ID},
		"example.org":                    {deploy.ID},
		`"die uberprufung" e-mail`:       {deploy.ID},
		"old":                            {},
		"new":                            {edited.ID},
		"deploy in:#general from:@ada":   {twice.ID, deploy.ID},
		"deploy before:2026-11-02":       {},
		"in:#secret":                     {hidden.ID},
		"it's \\ & | ! ( ) : * deploy":   {},
		"from:me after:2026-11-01 deplo": {twice.ID, hidden.ID, deploy.ID},
	} {
		if got := hitIDs(t, service.searchPart, asAda, q); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
	// An admin who is not a member finds nothing of the private channel.
	for _, q := range []string{"deploy", "in:#secret", "secret"} {
		if got := hitIDs(t, service.searchPart, asBob, q); slices.Contains(got, hidden.ID) {
			t.Errorf("bob found the private message with %q", q)
		}
	}
	if got := newestPages(t, service.searchPart, asAda, "deploy"); !slices.Equal(got, []uuid.UUID{hidden.ID, twice.ID, deploy.ID}) {
		t.Errorf("deploy, newest first: %v", got)
	}
	encryptedChannelHasNoIndex(t, pool, ada)
}

// newestPages searches newest first, a hit per page, following the cursor.
func newestPages(t *testing.T, service *search.Service, ctx context.Context, q string) []uuid.UUID {
	t.Helper()
	var got []uuid.UUID
	cursor := ""
	for range 5 {
		page, err := service.Search(ctx, q, search.Newest, cursor, 1)
		if err != nil {
			t.Fatalf("search %q: %v", q, err)
		}
		for _, r := range page.Items {
			got = append(got, r.ID)
		}
		if cursor = page.Next; cursor == "" {
			break
		}
	}
	return got
}

// The trigger leaves out an end-to-end encrypted channel's text, even
// when a version reaches the table.
func encryptedChannelHasNoIndex(t *testing.T, pool *pgxbackend.Pool, author uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	channel, message := uuid.NewV7(), uuid.NewV7()
	for _, s := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO chat.channels (id, kind, name, encrypted, created_by, created_at) VALUES ($1, 'public', 'vault', true, $2, now())`, []any{channel, author}},
		{`INSERT INTO chat.messages (id, channel_id, author_id, created_at) VALUES ($1, $2, $3, now())`, []any{message, channel, author}},
		{`INSERT INTO chat.message_versions (message_id, version, markdown, created_at) VALUES ($1, 1, 'deploy', now())`, []any{message}},
	} {
		if _, err := pool.Pool().Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := pool.Pool().QueryRow(ctx, `SELECT count(*) FROM chat.message_search WHERE message_id = $1`, message).Scan(&n); err != nil || n != 0 {
		t.Errorf("index rows of an encrypted message: %d, %v", n, err)
	}
}

// An answer's text is rewritten in place while it streams (PutFirstVersion
// updates version 1). The index leaves it out while the answer is open and
// takes its final text once when it closes; the app login cannot write
// the index itself.
func TestSearchIndexesAnAnswerOnceItCloses(t *testing.T) {
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	chats := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New())
	service := withSearch{chats, search.New(chats, store), channels.New(chats, store), messages.New(chats, store)}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	c, err := service.CreateChannel(ctx, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	m, err := service.Post(ctx, c.ID, chat.NewMessage{Markdown: "draft"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAnswer(t.Context(), m.ID, chat.Answer{State: chat.AnswerWriting}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"streamed", "streamed answer"} {
		if err := store.PutFirstVersion(t.Context(), chat.Version{MessageID: m.ID, Markdown: text, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if got := hitIDs(t, service.searchPart, ctx, "streamed"); len(got) != 0 {
		t.Errorf("an open answer is found: %v", got)
	}
	if err := store.SetAnswer(t.Context(), m.ID, chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if got := hitIDs(t, service.searchPart, ctx, "answer"); !slices.Equal(got, []uuid.UUID{m.ID}) {
		t.Errorf("the closed answer: %v", got)
	}
	if got := hitIDs(t, service.searchPart, ctx, "draft"); len(got) != 0 {
		t.Errorf("the text before the answer is still found: %v", got)
	}
	if _, err := pool.Pool().Exec(t.Context(), `DELETE FROM chat.message_search WHERE message_id = $1`, m.ID); err == nil {
		t.Error("the app login wrote the index")
	}
}
