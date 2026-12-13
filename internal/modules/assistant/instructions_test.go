// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// orgRule is the organization's instructions the run tests set.
const orgRule = "Never name a customer."

// governed has an admin set orgRule as the organization's instructions.
func (h *harness) governed() {
	h.t.Helper()
	if _, err := h.service.SetOrganizationInstructions(h.admin(), orgRule); err != nil {
		h.t.Fatal(err)
	}
}

// layered fails unless system holds Aiyori's rules, then orgRule, then
// the owner's instructions ("Be brief.", as harness.create sets them).
func layered(t *testing.T, system string) {
	t.Helper()
	rules := strings.Index(system, "These rules come from Aiyori")
	org := strings.Index(system, orgRule)
	own := strings.LastIndex(system, "Be brief.")
	if rules < 0 || org < rules || own < org {
		t.Errorf("not Aiyori's rules, the organization's, then the owner's: %q", system)
	}
}

// Admins set the organization's instructions; everyone signed in reads
// them; a member may not set them. The audit names their length, never
// their text.
func TestOnlyAdminsSetTheOrganizationsInstructions(t *testing.T) {
	h := newHarness(t)
	member, _ := h.member()
	if _, err := h.service.SetOrganizationInstructions(member, orgRule); !errors.Is(err, assistant.ErrForbidden) {
		t.Fatalf("a member set them: %v", err)
	}
	if got, err := h.service.SetOrganizationInstructions(h.admin(), "  "+orgRule+"\n"); err != nil || got != orgRule {
		t.Fatalf("set %q, %v", got, err)
	}
	if got, err := h.service.OrganizationInstructions(member); err != nil || got != orgRule {
		t.Errorf("a member reads %q, %v", got, err)
	}
	if _, err := h.service.OrganizationInstructions(t.Context()); err == nil {
		t.Error("read without a caller")
	}
	if got := h.audit.Actions(); !slices.Equal(got, []audit.Action{audit.AssistantInstructionsUpdated}) {
		t.Fatalf("actions %v", got)
	}
	if e := h.audit.Entries()[0]; e.Target != "assistant-instructions" || e.Details["length"] != "22" || len(e.Details) != 1 {
		t.Errorf("audit %+v", e)
	}
}

// They are as long as an assistant's at most; empty removes them.
func TestTheOrganizationsInstructionsAreBounded(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	if _, err := h.service.SetOrganizationInstructions(admin, strings.Repeat("a", 20001)); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Fatalf("too long: %v", err)
	}
	h.governed()
	if got, err := h.service.SetOrganizationInstructions(admin, ""); err != nil || got != "" {
		t.Fatalf("cleared %q, %v", got, err)
	}
	if got, _ := h.service.OrganizationInstructions(admin); got != "" {
		t.Errorf("still %q", got)
	}
}
