// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres_test

import (
	"io/fs"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/emoji/internal/postgres"
)

// The migrations and both logins' rights are embedded, so the migrate
// role finds them.
func TestTheMigrationsAreEmbedded(t *testing.T) {
	names, err := fs.Glob(postgres.Migrations(), "*.sql")
	if err != nil || len(names) == 0 {
		t.Errorf("migrations %v, %v", names, err)
	}
	for _, name := range []string{"rights.txt", "rights-work.txt"} {
		if _, err := fs.Stat(postgres.Rights(), name); err != nil {
			t.Error(err)
		}
	}
}

// A store of the work role only reads.
func TestAStoreWithoutAnOutboxRefusesChanges(t *testing.T) {
	if _, err := postgres.NewStore(nil, nil).Delete(t.Context(), nil); err == nil {
		t.Error("a store without an outbox deleted")
	}
}
