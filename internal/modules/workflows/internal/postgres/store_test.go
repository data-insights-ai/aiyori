// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres_test

import (
	"io/fs"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
)

// The migrations and the login's rights are embedded, so the migrate role
// finds them.
func TestTheMigrationsAreEmbedded(t *testing.T) {
	names, err := fs.Glob(postgres.Migrations(), "*.sql")
	if err != nil || len(names) == 0 {
		t.Errorf("migrations %v, %v", names, err)
	}
	if _, err := fs.Stat(postgres.Rights(), "rights.txt"); err != nil {
		t.Error(err)
	}
}
