// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
)

type announced struct {
	provider string
	err      error
}

func (a announced) FallbackProvider(context.Context) (string, error) { return a.provider, a.err }

// The api holds no fallback key: the provider the work role announced
// counts as the organization's, and nothing while none is announced or
// the announcement cannot be read.
func TestTheAnnouncedFallbackCountsWhereTheKeyIsNot(t *testing.T) {
	ada := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember, SessionID: uuid.NewV7()})
	keyed := func(a announced) (map[string]bool, error) {
		s := billing.NewService(billing.Ports{
			Store: assistanttest.NewBillingStore(assistanttest.NewRuns()), Spend: assistanttest.NewSpend(), Sealer: assistanttest.Sealer{},
			Models: assistanttest.TestModels, Announced: a,
		})
		return s.KeyedProviders(ada)
	}
	if got, err := keyed(announced{provider: "anthropic"}); err != nil || len(got) != 1 || !got["anthropic"] {
		t.Errorf("announced anthropic: %v, %v", got, err)
	}
	if got, err := keyed(announced{}); err != nil || len(got) != 0 {
		t.Errorf("none announced: %v, %v", got, err)
	}
	// Redis down: listed as unpaid, not refused.
	if got, err := keyed(announced{provider: "anthropic", err: errors.New("redis down")}); err != nil || len(got) != 0 {
		t.Errorf("a failed lookup: %v, %v", got, err)
	}
}
