// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// managing manages every scope and stores every skill.
type managing struct{ module.Skills }

func (managing) Manages(context.Context, identity.Principal, connectors.Scope, uuid.UUID) error {
	return nil
}

func (managing) Import(context.Context, connectors.ImportedSkill) error { return nil }

// Before the assistant module provides its skills, nobody manages a scope
// and an import stores none; once it does, they answer, read at each call.
func TestLateSkillsAnswerOnceProvided(t *testing.T) {
	var provided module.Skills
	late := connectors.Late(func() module.Skills { return provided })
	err := late.Manages(t.Context(), identity.Principal{}, connectors.ScopeOrganization, uuid.UUID{})
	if !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("before: %v", err)
	}
	err = late.Import(t.Context(), connectors.ImportedSkill{})
	if !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("an import before: %v", err)
	}
	provided = managing{}
	if err := late.Manages(t.Context(), identity.Principal{}, connectors.ScopeOrganization, uuid.UUID{}); err != nil {
		t.Errorf("after: %v", err)
	}
	if err := late.Import(t.Context(), connectors.ImportedSkill{}); err != nil {
		t.Errorf("an import after: %v", err)
	}
	err = connectors.Late(nil).Manages(t.Context(), identity.Principal{}, connectors.ScopeOrganization, uuid.UUID{})
	if !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("without a core: %v", err)
	}
}
