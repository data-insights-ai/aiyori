// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// assistantsCases are what an assistant.Store holds of the assistants'
// settings.
var assistantsCases = cases{
	{"settings are stored, read and deleted", storedSettings},
	{"an update counts the version up and refuses a stale one", updatedSettings},
	{"one default per owner, the organization's apart", defaults},
	{"the connectors are limited and the organization's instructions kept", limitsAndInstructions},
}

// settings stores an assistant's first settings at minute.
func settings(t *testing.T, s Stores, minute int) assistant.Settings {
	t.Helper()
	in := assistant.Settings{
		AssistantID: uuid.NewV7(), Provider: "anthropic", Model: "claude", Instructions: "Be brief.", UpdatedAt: at(minute), Version: 1, Web: true,
	}
	if err := s.Assistants.InsertSettings(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	return in
}

func storedSettings(t *testing.T, s Stores) {
	ctx := t.Context()
	first, second := settings(t, s, 1), settings(t, s, 2)
	got := must(s.Assistants.Settings(ctx, first.AssistantID))(t)
	got.UpdatedAt = got.UpdatedAt.UTC()
	if got.Provider != "anthropic" || got.Model != "claude" || got.Instructions != "Be brief." || !got.UpdatedAt.Equal(at(1)) || got.Version != 1 ||
		!got.Web || got.Browser || got.Workspace || got.Default || got.Connectors.Limited {
		t.Errorf("stored: %+v", got)
	}
	if _, err := s.Assistants.Settings(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown assistant: %v", err)
	}
	all := must(s.Assistants.AllSettings(ctx))(t)
	if len(all) != 2 || all[second.AssistantID].Model != "claude" {
		t.Errorf("all: %+v", all)
	}
	if err := s.Assistants.DeleteSettings(ctx, first.AssistantID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Assistants.Settings(ctx, first.AssistantID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}

func updatedSettings(t *testing.T, s Stores) {
	ctx := t.Context()
	in := settings(t, s, 1)
	if err := s.Assistants.SetConnectorLimit(ctx, in.AssistantID, assistant.ConnectorLimit{Limited: true, Connectors: []uuid.UUID{}}); err != nil {
		t.Fatal(err)
	}
	changed := in
	changed.Model, changed.Instructions, changed.UpdatedAt, changed.Browser, changed.Web = "sonnet", "Be thorough.", at(2), true, false
	changed.Connectors = assistant.ConnectorLimit{}
	if err := s.Assistants.UpdateSettings(ctx, changed); err != nil {
		t.Fatal(err)
	}
	got := must(s.Assistants.Settings(ctx, in.AssistantID))(t)
	if got.Model != "sonnet" || got.Instructions != "Be thorough." || !got.UpdatedAt.Equal(at(2)) || got.Version != 2 || !got.Browser || got.Web {
		t.Errorf("updated: %+v", got)
	}
	if !got.Connectors.Limited {
		t.Errorf("an update keeps the connector limit: %+v", got.Connectors)
	}
	if err := s.Assistants.UpdateSettings(ctx, changed); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("an update of version 1 again: %v", err)
	}
	stranger := changed
	stranger.AssistantID = uuid.NewV7()
	if err := s.Assistants.UpdateSettings(ctx, stranger); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("an update of an unknown assistant: %v", err)
	}
}

func defaults(t *testing.T, s Stores) {
	ctx := t.Context()
	org, other, ada := settings(t, s, 1), settings(t, s, 2), settings(t, s, 3)
	owner := uuid.NewV7()
	isDefault := func(in assistant.Settings) bool {
		t.Helper()
		return must(s.Assistants.Settings(ctx, in.AssistantID))(t).Default
	}
	if err := s.Assistants.SetDefault(ctx, org.AssistantID, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Assistants.SetDefault(ctx, ada.AssistantID, &owner, true); err != nil {
		t.Fatal(err)
	}
	if !isDefault(org) || !isDefault(ada) || isDefault(other) {
		t.Error("the organization's and ada's defaults")
	}
	if err := s.Assistants.SetDefault(ctx, other.AssistantID, nil, true); err != nil {
		t.Fatal(err)
	}
	if isDefault(org) || !isDefault(other) || !isDefault(ada) {
		t.Error("another organization default replaces the one before, the owner's stays")
	}
	if err := s.Assistants.SetDefault(ctx, ada.AssistantID, &owner, false); err != nil {
		t.Fatal(err)
	}
	if isDefault(ada) {
		t.Error("cleared")
	}
	if got := must(s.Assistants.Settings(ctx, other.AssistantID))(t).Version; got != 1 {
		t.Errorf("a default leaves the version: %d", got)
	}
	defaults := 0
	for _, in := range must(s.Assistants.AllSettings(ctx))(t) {
		if in.Default {
			defaults++
		}
	}
	if defaults != 1 {
		t.Errorf("defaults among all: %d", defaults)
	}
}

func limitsAndInstructions(t *testing.T, s Stores) {
	ctx := t.Context()
	in := settings(t, s, 1)
	allowed := []uuid.UUID{uuid.NewV7(), uuid.NewV7()}
	if err := s.Assistants.SetConnectorLimit(ctx, in.AssistantID, assistant.ConnectorLimit{Limited: true, Connectors: allowed}); err != nil {
		t.Fatal(err)
	}
	got := must(s.Assistants.Settings(ctx, in.AssistantID))(t)
	if !got.Connectors.Limited || !slices.Equal(got.Connectors.Connectors, allowed) || got.Version != 1 {
		t.Errorf("limited: %+v", got)
	}
	if err := s.Assistants.SetConnectorLimit(ctx, in.AssistantID, assistant.ConnectorLimit{}); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Assistants.Settings(ctx, in.AssistantID))(t); got.Connectors.Limited {
		t.Errorf("unlimited: %+v", got.Connectors)
	}
	if text := must(s.Assistants.OrganizationInstructions(ctx))(t); text != "" {
		t.Errorf("no instructions yet: %q", text)
	}
	for _, text := range []string{"Answer in English.", "Answer in German."} {
		if err := s.Assistants.SetOrganizationInstructions(ctx, text, uuid.NewV7(), at(2)); err != nil {
			t.Fatal(err)
		}
	}
	if text := must(s.Assistants.OrganizationInstructions(ctx))(t); text != "Answer in German." {
		t.Errorf("instructions: %q", text)
	}
}
