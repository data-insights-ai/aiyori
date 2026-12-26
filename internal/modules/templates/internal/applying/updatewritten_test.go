// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"bytes"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
)

// What a written template created follows it once its author changed it,
// as what a shipped one created follows a release.
func TestAWrittenTemplateIsUpdatedOnceItsAuthorChangedIt(t *testing.T) {
	w := newWorldOf(t, kit())
	ctx := w.as(w.owner)
	shipped, _, err := w.templates.Definition(ctx, "kit")
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := w.templates.Create(ctx, templates.ScopePerson, shipped.JSON)
	if err != nil {
		t.Fatal(err)
	}
	a := w.apply(ctx, applying.Request{
		TemplateID: tpl.ID, Version: 1, Assistant: newAssistant, Values: map[string]any{"channel": w.channel.String()}, SkillDigests: map[int]string{6: "d1"},
	})
	changed := bytes.Replace(shipped.JSON, []byte("Be kind."), []byte("Be brief."), 1)
	if _, err := w.templates.Update(ctx, tpl.ID, 1, "", changed); err != nil {
		t.Fatal(err)
	}
	a = w.update(a.ID, applying.UpdateRequest{})
	if a.Source != templates.SourceWritten || a.TemplateID != tpl.ID || a.Version != 2 {
		t.Errorf("updated to %s %s, version %d", a.Source, a.TemplateID, a.Version)
	}
	if got := w.assistants.all[a.Parts[0].ID].Instructions; got != "Be brief." {
		t.Errorf("instructions %q", got)
	}
}
