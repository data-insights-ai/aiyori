// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
)

// On a demo instance no hook is bound to a channel, as a visitor's
// channel goes when the visit ends.
func TestDemoModeRefusesAChannelsHook(t *testing.T) {
	s := hooks.NewService(hooks.Ports{Store: assistanttest.NewHooks(), Demo: true})
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	if _, err := s.Create(admin, hooks.Hook{Scope: hooks.ScopeChannel, OwnerID: uuid.NewV7(), Name: "x"}); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a channel's hook in demo mode = %v, want ErrForbidden", err)
	}
}
