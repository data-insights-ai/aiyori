// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
)

// An applied template's change reaches its owner, or the admins, and the
// one who applied it: a member who applied with the organization's
// assistant sees it in their list too.
func TestAnAppliedTemplatesChangeReachesItsOwnerAndApplier(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	for _, c := range []struct {
		name string
		ev   templates.AppliedEvent
		want []string
	}{
		{"own", templates.AppliedEvent{AppliedID: uuid.NewV7(), OwnerID: ada, AppliedBy: ada}, []string{identity.UserTopic(ada)}},
		{"the organization's", templates.AppliedEvent{AppliedID: uuid.NewV7(), AppliedBy: bob}, []string{identity.AdminsTopic, identity.UserTopic(bob)}},
		{"another's", templates.AppliedEvent{AppliedID: uuid.NewV7(), OwnerID: ada, AppliedBy: bob}, []string{identity.UserTopic(ada), identity.UserTopic(bob)}},
		{"an applier erased", templates.AppliedEvent{AppliedID: uuid.NewV7(), OwnerID: ada}, []string{identity.UserTopic(ada)}},
	} {
		if got := c.ev.Topics(); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
