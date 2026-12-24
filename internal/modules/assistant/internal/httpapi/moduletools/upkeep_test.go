// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletools_test

import (
	"context"
	"encoding/json/jsontext"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// paper offers reading, editing and creating the channel's documents, and
// one tool of an upkeep's name that is a person's own.
type paper struct {
	at *[]module.AssistantToolContext
}

func (paper) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	schema := map[string]any{"type": "object"}
	return module.ToolOffer{Tools: []module.AssistantTool{
		{Name: "read_document", Inside: true, Schema: schema}, {Name: "create_document", Inside: true, Writes: true, Schema: schema},
		{Name: "edit_document", Schema: schema},
	}}, nil
}

func (p paper) Call(_ context.Context, at module.AssistantToolContext, _ string, _ jsontext.Value) (module.ToolResult, error) {
	*p.at = append(*p.at, at)
	return module.ToolResult{Text: "read"}, nil
}

// An upkeep, which no message asked and which answers nowhere, has only
// the tools that keep the channel's document; its call says there is no
// answer to look up.
func TestAnUpkeepHasOnlyItsDocumentsTools(t *testing.T) {
	t.Parallel()
	person := uuid.NewV7()
	run := runs.Run{ID: uuid.NewV7(), RequestedBy: person, AssistantID: uuid.NewV7(), State: chat.AnswerWriting}
	granted := grant(person, uuid.UUID{}, runs.PlaceUpkeep)
	granted.AssistantID = run.AssistantID
	var called []module.AssistantToolContext
	h := &holds{held: map[uuid.UUID]uuid.UUID{}}
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{}, Sources: func() []module.AssistantTools { return []module.AssistantTools{paper{&called}} },
		Runs: recordedRuns{run.ID: run}, Grants: grants{run.ID: granted}, Holds: h, Callers: callers{},
		Rules: hooks.NewService(hooks.Ports{Store: assistanttest.NewHooks()}), Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c, at := moduletools.NewClient(base, srv.Client()), module.AssistantToolContext{RunID: run.ID}
	list, err := c.Tools(t.Context(), at)
	if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != "read_document" {
		t.Errorf("offered %+v %v", list, err)
	}
	if _, err := c.Call(t.Context(), at, "read_document", jsontext.Value(`{}`), uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	if len(called) != 1 || !called[0].NoAnswer || !called[0].Unattended || len(h.held) != 0 {
		t.Errorf("called as %+v, held %v", called, h.held)
	}
	for _, name := range []string{"create_document", "edit_document"} {
		if _, err := c.Call(t.Context(), at, name, jsontext.Value(`{}`), uuid.UUID{}); err == nil {
			t.Errorf("%s ran", name)
		}
	}
}
