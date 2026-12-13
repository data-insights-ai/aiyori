// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// A destination's id is read by the format its module declares: the id,
// or a link to it; a format that does not compile refuses rather than
// fails the run, and a kind without a format takes nothing.
func TestADestinationTakesItsModulesFormat(t *testing.T) {
	file := module.ToolDestination{Kind: module.DestinationFile, Format: module.IDFormat{
		ID: `[a-z0-9]+`, Links: []string{`(`, `^https://files\.example/f/([a-z0-9]+)`}, Names: "a file's id or link",
	}}
	for in, want := range map[string]string{"https://files.example/f/a1/edit": "a1", " a1 ": "a1"} {
		got, err := file.Normal(in)
		if err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if _, err := file.Normal("https://files.example/f/A1"); err == nil || err.Error() != "a file's id or link" {
		t.Errorf("an id the format does not match: %v", err)
	}
	query := module.ToolDestination{Kind: module.DestinationFile, Format: module.IDFormat{
		ID: `[a-z0-9]+`, Params: []module.LinkParam{{Host: "files.example", Name: "id"}},
	}}
	if got, err := query.Normal("https://files.example/open?id=a1&id=b2"); err != nil || got != "a1" {
		t.Errorf("a parameter is read as a browser reads it, the first: %q %v", got, err)
	}
	for _, in := range []string{"https://files.example/open?id=&id=b2", "https://files.example/open?id=a1\n&id=b2"} {
		if _, err := query.Normal(in); err == nil {
			t.Errorf("%q was taken", in)
		}
	}
	broken := module.ToolDestination{Kind: module.DestinationFile, Format: module.IDFormat{ID: `(`}}
	if _, err := broken.Normal("a1"); err == nil {
		t.Error("a format that does not compile took an id")
	}
	if _, err := (module.ToolDestination{Kind: module.DestinationEvent}).Normal("a1"); err == nil || err.Error() != "an id" {
		t.Errorf("a kind without a format: %v", err)
	}
}

// A group reads in the words of the connector that provides it, else in
// the first a module gave.
func TestAGroupReadsInItsProvidersWords(t *testing.T) {
	acme, other := uuid.NewV7(), uuid.NewV7()
	groups := []module.ToolGroup{
		{Name: module.ToolGroupDrive, Connector: acme, Does: "Acme Drive"},
		{Name: module.ToolGroupDrive, Connector: other, Does: "Other Drive"},
	}
	if g, ok := module.GroupOf(groups, module.ToolGroupDrive, other); !ok || g.Does != "Other Drive" {
		t.Errorf("at its connector: %+v %v", g, ok)
	}
	if g, ok := module.GroupOf(groups, module.ToolGroupDrive, uuid.UUID{}); !ok || g.Does != "Acme Drive" {
		t.Errorf("without one: %+v %v", g, ok)
	}
	if _, ok := module.GroupOf(groups, module.ToolGroupMail, acme); ok {
		t.Error("a group nobody words")
	}
}
