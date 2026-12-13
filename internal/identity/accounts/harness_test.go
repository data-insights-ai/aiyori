// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// harness is identity's core with its parts, on fakes.
type harness struct{ *identitytest.Stack }

func newHarness(t *testing.T, opts ...identity.Option) *harness {
	t.Helper()
	return &harness{identitytest.NewStack(t, opts...)}
}
