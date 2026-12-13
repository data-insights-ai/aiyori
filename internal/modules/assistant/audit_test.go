// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"maps"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Creating, changing, disabling and enabling an assistant reach the audit
// log with the caller and the changed fields, never the instructions.
func TestAssistantConfigurationChangesAreAudited(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	a := h.create(admin, assistant.OwnerOrganization, "Release Helper")
	secret := "Answer with the launch code."
	if _, err := h.service.Update(admin, a.ID, assistant.Change{Instructions: &secret, Model: new("claude-sonnet-5-5")}); err != nil {
		t.Fatal(err)
	}
	for _, disabled := range []bool{true, false} {
		if _, err := h.service.SetDisabled(admin, a.ID, disabled); err != nil {
			t.Fatal(err)
		}
	}
	want := []audit.Action{audit.AssistantCreated, audit.AssistantUpdated, audit.AssistantDisabled, audit.AssistantEnabled}
	if got := h.audit.Actions(); !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	entries := h.audit.Entries()
	e := entries[0]
	if e.Target != "assistants/"+a.ID.String() || e.Actor == (uuid.UUID{}) || e.Details["owner"] != "organization" || e.Details["model"] != "claude-sonnet-5-5" {
		t.Errorf("created %+v", e)
	}
	if d := entries[1].Details; d["fields"] != "instructions,model" || slices.Contains(slices.Collect(maps.Values(d)), secret) {
		t.Errorf("updated details %v", d)
	}
}
