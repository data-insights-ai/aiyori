// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// On a demo instance no skill is bound to a channel, uploaded or
// imported, as a visitor's channel goes when the visit ends.
func TestDemoModeRefusesAChannelsSkill(t *testing.T) {
	s := skills.NewService(skills.Ports{Store: assistanttest.NewSkills(), Demo: true})
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	channel := uuid.NewV7()
	if _, err := s.Create(admin, skills.NewSkill{Scope: skills.ScopeChannel, OwnerID: channel}); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a channel's skill in demo mode = %v, want ErrForbidden", err)
	}
	if _, err := s.Import(admin, skills.Imported{Scope: skills.ScopeChannel, OwnerID: channel}); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("an imported channel's skill in demo mode = %v, want ErrForbidden", err)
	}
}
