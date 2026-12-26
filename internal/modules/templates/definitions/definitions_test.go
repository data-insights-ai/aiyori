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
	want := []string{
		"daily-standup.yaml", "dashboard.yaml", "incident-companion.yaml", "onboarding-buddy.yaml", "support-triage.yaml", "weekly-digest.yaml",
	}
	if err != nil || !slices.Equal(names, want) {
		t.Errorf("shipped %v, %v", names, err)
	}
}
