// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package visitors_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
)

// harness is identity's core with its demo visitors.
type harness struct {
	*identitytest.Stack
	visitors *visitors.Service
}

func newHarness(t *testing.T, opts ...identity.Option) *harness {
	t.Helper()
	stack := identitytest.NewStack(t, opts...)
	return &harness{Stack: stack, visitors: visitors.New(stack.Service, stack.Store)}
}
