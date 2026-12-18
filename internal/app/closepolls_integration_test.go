// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/settings"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// `aiyori close-anonymous-polls`, wired as the command runs, closes an
// anonymous poll with votes: closing derives the voters from their keys,
// so the command loads SECRETS_KEK as the api does.
func TestCloseAnonymousPollsClosesAPollWithVotes(t *testing.T) {
	pool, _ := testdb.New(t)
	for name, value := range map[string]string{
		"PUBLIC_URL":          "https://chat.example.org",
		"AUDIT_CHAIN_KEY":     strings.Repeat("a1", 32),
		"AUDIT_CURSOR_KEY":    strings.Repeat("b2", 32),
		"AUDIT_RETENTION_KEY": strings.Repeat("c3", 32),
		"SECRETS_KEK":         strings.Repeat("d4", 32),
	} {
		t.Setenv(name, value)
	}
	var errs []error
	kek := settings.LoadKEK(settings.SecretsKEK, &errs)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	// The api's store, which holds the key, takes the votes.
	ada, bob, cyd := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	store := chatpostgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil), chatpostgres.WithSecrets(kek))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true, cyd: true}, membackend.New())
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	rooms := channels.New(service, store)
	c, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	m, err := messages.New(service, store).Post(as(ada), c.ID, chat.NewMessage{Markdown: "Which color?", Poll: &chat.NewPoll{
		Options: []string{"Red", "Green"}, Ballot: chat.BallotAnonymous, Votes: chat.VotesFinal,
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{bob, cyd} {
		_, err := rooms.Join(as(id), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		_, err = forms.New(service, store).Answer(as(id), m.ID, chat.Answering{
			Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{"2"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	err = closeAnonymousPolls(func(fn func(*pgxbackend.Pool) error) error { return fn(pool) }, slog.New(slog.DiscardHandler), &out)
	if err != nil || out.String() != "closed 1 anonymous polls\n" {
		t.Fatalf("the command: %q, %v; want the poll closed", out.String(), err)
	}
	var voters int
	err = pool.Pool().QueryRow(t.Context(), `SELECT count(*) FROM chat.poll_voters WHERE message_id = $1`, m.ID).Scan(&voters)
	if err != nil || voters != 2 {
		t.Errorf("closing named %d voters, %v; want bob and cyd", voters, err)
	}
}
