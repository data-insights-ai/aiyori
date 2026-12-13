// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

func TestTheToolsTakeALinkForAnID(t *testing.T) {
	if id := google.DriveFileIDOf("https://docs.google.com/document/d/1AbC_d-9/edit?usp=sharing"); id != "1AbC_d-9" {
		t.Errorf("a Docs link: %q", id)
	}
	if id := google.DriveFileIDOf("https://drive.google.com/open?id=XyZ"); id != "XyZ" {
		t.Errorf("an open link: %q", id)
	}
	if id := google.MailIDOf("https://mail.google.com/mail/u/0/#inbox/m1"); id != "m1" {
		t.Errorf("a Gmail link: %q", id)
	}
}

// Every tool that writes where others may see it (a mail, an event's
// attendees, a file or document that may be shared) asks after any tool
// result unless a trust rule lifts it past the judge, so what the model
// read cannot steer it unchecked to carry the person's data there; a
// spreadsheet's formulas, which fetch URLs, are a guarded action. Only labels and drafts, which stay in the person's
// own mailbox, are lifted by an organization rule alone.
func TestToolsThatReachOthersAskAfterAToolResult(t *testing.T) {
	ownOnly := []string{google.ToolMyMailDraft, google.ToolMyMailModify}
	for name, spec := range google.AssistantToolSpecs {
		if spec.Writes && !spec.Sends && !slices.Contains(ownOnly, name) {
			t.Errorf("%s writes but does not ask after a tool result", name)
		}
	}
	// Whatever a spreadsheet takes as a formula is a guarded action.
	for _, name := range []string{google.ToolSheetsEdit, google.ToolDriveCreate} {
		spec := google.AssistantToolSpecs[name]
		props, _ := spec.Schema["properties"].(map[string]any)
		if spec.GuardWhen["formulas"] != module.GuardFormulas || props["formulas"] == nil {
			t.Errorf("%s %+v", name, spec)
		}
	}
}
