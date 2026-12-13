// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/previews"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/previewstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against its schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	previewstest.StoreContract(t, func(t *testing.T) (previews.Store, func() previews.Message) {
		pool, _ := testdb.New(t)
		s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
		return s, func() previews.Message { return message(t, pool) }
	})
}

// A message that is gone takes no previews: the foreign key the fake does
// not have.
func TestAMessageThatIsGoneTakesNoPreviews(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	gone := previews.Message{ID: uuid.NewV7(), ChannelID: message(t, pool).ChannelID}
	if err := s.Replace(t.Context(), gone, []string{"https://a.example.com"}, time.Now(), true); !errors.Is(err, previews.ErrGone) {
		t.Errorf("a message that is gone: %v", err)
	}
}

// message stores a channel and a message in chat's tables, as the app
// login may, for the previews' foreign key; a module reaches no core
// adapter.
func message(t *testing.T, pool *pgxbackend.Pool) previews.Message {
	t.Helper()
	m := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	author := uuid.NewV7()
	_, err := pool.Pool().Exec(t.Context(),
		`INSERT INTO chat.channels (id, kind, name, created_by, created_at) VALUES ($1, 'public', $2, $3, now())`,
		m.ChannelID, "links-"+m.ChannelID.String(), author)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Pool().Exec(t.Context(),
		`INSERT INTO chat.messages (id, channel_id, author_id, created_at) VALUES ($1, $2, $3, now())`, m.ID, m.ChannelID, author)
	if err != nil {
		t.Fatal(err)
	}
	return m
}
