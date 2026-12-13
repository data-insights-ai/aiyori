// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package schema_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// The database's errors reach chat's callers as chat's: no row is not
// found, a taken name a conflict that names the field, a change of no row
// not found.
func TestTheDatabasesErrorsAreChats(t *testing.T) {
	if err := schema.Err(pgx.ErrNoRows); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("no rows: %v", err)
	}
	if err := schema.Err(&pgconn.PgError{Code: "23505", ConstraintName: "channels_name"}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("taken name: %v", err)
	}
	if err := schema.One(0, nil); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("no row changed: %v", err)
	}
	if err := schema.One(1, nil); err != nil {
		t.Errorf("one row changed: %v", err)
	}
}

// A text matches only itself in ILIKE.
func TestLikeEscapesTheWildcards(t *testing.T) {
	if got := schema.Like(`50%_off\`); got != `50\%\_off\\` {
		t.Errorf("like %q", got)
	}
}
