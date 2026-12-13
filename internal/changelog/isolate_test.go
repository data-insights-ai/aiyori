// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog_test

import (
	"os"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/gittest"
)

// The code under test runs git; inside a git operation it must still read
// the test's repository, not this one.
func TestMain(m *testing.M) {
	gittest.Isolate()
	os.Exit(m.Run())
}
