// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package searching_test

import (
	"context"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/handbook"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools/searching"
)

// guide answers every query with one section and keeps who asked.
type guide struct{ asked identity.Principal }

func (g *guide) Search(ctx context.Context, q handbook.Query) (handbook.Result, error) {
	g.asked, _ = identity.PrincipalFrom(ctx)
	return handbook.Result{Sections: []handbook.Section{{Page: "Assistants", Heading: "Translate", Link: "/docs/x#translate", Text: q.Q}}}, nil
}

// search_handbook searches as the person who asked, whoever runs the
// tool, and answers each section with its link.
func TestTheHandbookIsSearchedAsTheAsker(t *testing.T) {
	g := &guide{}
	asker := identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember}
	tool := searching.HandbookFor(g, asker)
	call := runs.ToolCall{ID: "h1", Name: "search_handbook", Input: map[string]any{"query": "translate a message"}}
	args, err := tool.Prepare(t.Context(), &call)
	if err != nil {
		t.Fatal(err)
	}
	out, err := tool.Run(t.Context(), args)
	if err != nil {
		t.Fatal(err)
	}
	text, err := out.Encode(out.Texts)
	if err != nil || !strings.Contains(text, `"link":"/docs/x#translate"`) || !strings.Contains(text, "translate a message") {
		t.Errorf("result %s, %v", text, err)
	}
	if g.asked.UserID != asker.UserID {
		t.Errorf("searched as %+v", g.asked)
	}
}
