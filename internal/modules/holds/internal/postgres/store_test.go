// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres_test

import (
	"io/fs"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres"
)

// The migrations and both logins' rights are embedded, so the migrate
// role finds them.
func TestTheMigrationsAreEmbedded(t *testing.T) {
	names, err := fs.Glob(postgres.Migrations(), "*.sql")
	if err != nil || len(names) != 2 {
		t.Errorf("migrations %v, %v", names, err)
	}
	for _, name := range []string{"rights.txt", "rights-work.txt"} {
		if _, err := fs.Stat(postgres.Rights(), name); err != nil {
			t.Error(err)
		}
	}
}

// A change outside a transaction is refused: the holds lock and the
// events need one.
func TestChangesNeedATransaction(t *testing.T) {
	if err := postgres.NewStore(nil, nil).LockHolds(t.Context()); err == nil {
		t.Error("the holds lock outside a transaction")
	}
	if err := postgres.NewExports(nil, nil, nil).Enqueue(t.Context(), [16]byte{}); err == nil {
		t.Error("a job outside a transaction")
	}
}
