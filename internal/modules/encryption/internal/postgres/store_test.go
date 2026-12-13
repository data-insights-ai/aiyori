// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
)

// A missing row is not found and a taken key a conflict, such as a second
// commit from one epoch.
func TestDatabaseErrorsMapToTheModules(t *testing.T) {
	if err := mapErr(pgx.ErrNoRows); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("no rows: %v", err)
	}
	if err := mapErr(&pgconn.PgError{Code: "23505"}); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("unique: %v", err)
	}
	if Migrations() == nil || Rights() == nil {
		t.Error("no schema")
	}
}
