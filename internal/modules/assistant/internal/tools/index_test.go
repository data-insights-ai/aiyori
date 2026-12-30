// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
)

// The model is told what it misses and where the person fixes it, one
// line each, rather than claiming it has no such tool.
func TestTheNoteSaysWhatIsMissingAndWhereItIsFixed(t *testing.T) {
	t.Parallel()
	note := Index{
		Groups: moduletest.ToolGroups,
		Modules: []module.MissingTools{
			{Group: module.ToolGroupMail, Reason: module.MissingNotConnected},
			{Group: module.ToolGroupMail, Reason: module.MissingFailed},
			{Group: module.ToolGroupCalendar, Reason: module.MissingDisabled},
			{Group: module.ToolGroupDrive, Reason: module.MissingScope, Scope: identity.ScopeDriveRead},
		},
		Connectors: []connectors.Missing{{Title: "Linear", NotConnected: true}, {Title: "CRM"}, {Title: "Jira", Restricted: true}, {Err: errors.New("db")}},
	}.Note(offersAll{}, "", nil)
	for _, want := range []string{
		"mail at Acme (mail_*)", "Settings → Connectors", "Administration → AI → Connectors", "lacks the scope drive:read",
		`"Linear": not connected`, "Settings", `"CRM": temporarily unavailable`, `"Jira": the owner of this assistant limited`,
	} {
		if !strings.Contains(note, want) {
			t.Errorf("the note lacks %q:\n%s", want, note)
		}
	}
	if strings.Count(note, "\n- ") != 6 {
		t.Errorf("one line per group and titled connector:\n%s", note)
	}
	missing := []module.MissingTools{{Group: module.ToolGroupMail, Reason: module.MissingRestricted}}
	limited := Index{Groups: moduletest.ToolGroups, Modules: missing}.Note(offersAll{}, "", nil)
	if !strings.Contains(limited, "mail at Acme (mail_*)") || !strings.Contains(limited, "the owner of this assistant limited") {
		t.Errorf("a group of a limited connector:\n%s", limited)
	}
	visitor := Index{Visitor: true}.Note(offersAll{}, "", nil)
	if !strings.Contains(visitor, "its documents") || !strings.Contains(visitor, "adds you to the channel") {
		t.Errorf("where it is no member:\n%s", visitor)
	}
	if (Index{}).Note(offersAll{}, "", nil) != "" {
		t.Error("a run that misses nothing gets a note")
	}
}

// failingModules are modules' tools the api cannot list.
type failingModules struct{}

func (failingModules) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{}, errors.New("api down")
}

func (failingModules) Call(context.Context, module.AssistantToolContext, string, jsontext.Value, uuid.UUID) (module.ToolResult, error) {
	return module.ToolResult{}, module.ErrUnknownTool
}

// When the api cannot list the modules' tools, the run answers without
// them and names no group as failed: no source said it would serve one,
// and a channel may have no mailbox at all. The note says the tools could
// not be listed; when the api refused the run (a key revoked, a grant
// ended), only that they are not available for this request, without
// advice to try again.
func TestUnlistedModuleToolsNameNoGroup(t *testing.T) {
	t.Parallel()
	offer, err := WithModuleTools(t.Context(), failingModules{}, ToolRun{RunID: uuid.NewV7(), Chain: offersAll{}, Tools: map[string]Tool{}})
	if err == nil || len(offer.Tools) != 0 || len(offer.Missing) != 0 {
		t.Fatalf("%+v %v", offer, err)
	}
	note := Index{ModulesErr: err}.Note(offersAll{}, "", nil)
	if !strings.Contains(note, "could not be listed now") || strings.Contains(note, "mailbox") {
		t.Errorf("an unlisted run: %s", note)
	}
	refused := Index{ModulesErr: fmt.Errorf("assistant tools: %w", ErrNotGranted)}.Note(offersAll{}, "", nil)
	if !strings.Contains(refused, "not available for this request.") || strings.Contains(refused, "again") || strings.Contains(refused, "mailbox") {
		t.Errorf("a refused run: %s", refused)
	}
}

// Recipients implements tools.ModuleTools: none beyond the input.
func (failingModules) Recipients(context.Context, module.AssistantToolContext, string, jsontext.Value) ([]string, error) {
	return nil, module.ErrUnknownTool
}
