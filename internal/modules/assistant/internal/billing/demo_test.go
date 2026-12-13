// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// On a demo instance no key is bound to a channel, as a visitor's channel
// goes when the visit ends.
func TestDemoModeRefusesAChannelsKey(t *testing.T) {
	s := billing.NewService(billing.Ports{
		Store: assistanttest.NewBillingStore(assistanttest.NewRuns()), Spend: assistanttest.NewSpend(), Sealer: assistanttest.Sealer{},
		Models: assistanttest.TestModels, Demo: true,
	})
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	in := billing.NewKey{Scope: runs.ScopeChannel, ChannelID: uuid.NewV7(), Provider: "anthropic", Secret: runs.Secret("sk-test-only")}
	if _, err := s.CreateKey(admin, in); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a channel's key in demo mode = %v, want ErrForbidden", err)
	}
}
