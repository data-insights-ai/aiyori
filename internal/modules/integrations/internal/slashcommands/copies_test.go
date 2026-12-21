// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands_test

import (
	"bytes"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// A command the upgrade copied is its workflow's from then on: the menu
// and its own operations leave it, its row is the workflow's endpoint and
// signs with its secret, rotating writes the row, and a workflow that
// stops turns it into the workflow's endpoint alone, which the release
// before runs no more after a rollback; one that goes deletes it.
func TestACopiedCommandIsItsWorkflows(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	c := command(h, admin, "deploy", module.SlashPublic)
	if err := h.MarkCopied(c.ID); err != nil {
		t.Fatal(err)
	}
	list, err := h.Commands.RegisteredCommands(admin)
	if err != nil || len(list) != 0 {
		t.Errorf("registered %+v, %v", list, err)
	}
	if _, err := h.Commands.RotateCommandSecret(admin, c.ID); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("rotate as a command: %v", err)
	}
	row, err := h.Store.WorkflowEndpoint(t.Context(), c.ID, "https://cmd.example.org/deploy")
	if err != nil || row.ID != c.ID {
		t.Fatalf("the workflow's endpoint: %+v %v", row, err)
	}
	if _, err := h.Service.RotateWorkflowSecret(t.Context(), c.ID); err != nil {
		t.Fatal(err)
	}
	rotated, err := h.Store.IntegrationByID(t.Context(), c.ID)
	if err != nil || bytes.Equal(rotated.SecretSalt, row.SecretSalt) || rotated.Kind != integrations.KindCommand {
		t.Fatalf("rotating wrote %+v, %v", rotated, err)
	}
	if err := h.Service.SetCopySource(t.Context(), c.ID, module.CopySourcePaused, uuid.UUID{}, true); err != nil {
		t.Fatal(err)
	}
	retired, err := h.Store.WorkflowEndpoint(t.Context(), c.ID, "https://cmd.example.org/deploy")
	if err != nil || retired.Kind != integrations.KindEndpoint || !bytes.Equal(retired.SecretSalt, rotated.SecretSalt) {
		t.Fatalf("retired: %+v %v", retired, err)
	}
	state, err := h.Service.CopySource(t.Context(), c.ID)
	if err != nil || state != module.CopySourcePaused {
		t.Errorf("retired: %q, %v", state, err)
	}
	if err := h.Service.SetCopySource(t.Context(), c.ID, module.CopySourceGone, uuid.UUID{}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.IntegrationByID(t.Context(), c.ID); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}

// A copied command whose workflow runs again is a command again, with
// the visibility it was copied with, so a rollback after it keeps
// it working; one changed since the copy read it is not marked copied.
func TestACopiedCommandResumesWithItsWorkflow(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	c := command(h, admin, "deploy", module.SlashPrivate)
	read, err := h.Store.IntegrationByID(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	stale := read
	stale.URL = "https://cmd.example.org/before"
	if err := h.Service.MarkCopiedAsRead(t.Context(), stale); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("marked as read before an edit: %v; want a conflict", err)
	}
	if err := h.Service.MarkCopiedAsRead(t.Context(), read); err != nil {
		t.Fatal(err)
	}
	if err := h.Service.SetCopySource(t.Context(), c.ID, module.CopySourcePaused, uuid.UUID{}, true); err != nil {
		t.Fatal(err)
	}
	if err := h.Service.SetCopySource(t.Context(), c.ID, module.CopySourceActive, uuid.NewV7(), true); err != nil {
		t.Fatal(err)
	}
	got, err := h.Store.IntegrationByID(t.Context(), c.ID)
	if err != nil || got.Kind != integrations.KindCommand || got.Visibility != module.SlashPrivate || got.WorkflowID != (uuid.UUID{}) {
		t.Errorf("resumed: %+v %v; want the private command it was copied as", got, err)
	}
	ids, err := h.Service.CopiedSources(t.Context(), uuid.UUID{}, 10)
	if err != nil || len(ids) != 1 {
		t.Errorf("copied sources %v, %v", ids, err)
	}
	state, err := h.Service.CopySource(t.Context(), c.ID)
	if err != nil || state != module.CopySourcePrivileged {
		t.Errorf("resumed: %q, %v", state, err)
	}
}
