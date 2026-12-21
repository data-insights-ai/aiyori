// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package externalagents_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// harness is identity's core with its accounts that are not people.
type harness struct {
	*identitytest.Stack
	accounts *externalagents.Service
}

func newHarness(t *testing.T, opts ...identity.Option) *harness {
	t.Helper()
	stack := identitytest.NewStack(t, opts...)
	return &harness{Stack: stack, accounts: externalagents.New(stack.Service, stack.Store)}
}
