// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definitions_test

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
)

// The release ships these templates of docs/explanation/templates.md
// ("Shipped templates").
func TestTheReleaseShipsItsTemplates(t *testing.T) {
	names, err := fs.Glob(definitions.FS, "*.yaml")
	if err != nil || !slices.Equal(names, []string{"daily-standup.yaml", "dashboard.yaml", "incident-companion.yaml", "weekly-digest.yaml"}) {
		t.Errorf("shipped %v, %v", names, err)
	}
}
