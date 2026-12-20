// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definitions_test

import (
	"io/fs"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
)

// The release ships the templates of docs/explanation/templates.md ("Shipped
// templates") that need no document.
func TestTheReleaseShipsTheDailyStandup(t *testing.T) {
	names, err := fs.Glob(definitions.FS, "*.yaml")
	if err != nil || len(names) == 0 || names[0] != "daily-standup.yaml" {
		t.Errorf("shipped %v, %v", names, err)
	}
}
