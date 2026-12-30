// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletools_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// board is a source with one writing tool inside the conversation, one
// that stores a draft for the person and one that is judged elsewhere; at records each call's run.
type board struct {
	at *[]module.AssistantToolContext
}

func (board) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{Tools: []module.AssistantTool{{
		Name: "edit_board", Group: "board", Writes: true, Inside: true, Needs: identity.ScopeChannelDocumentsWrite, Schema: map[string]any{"type": "object"},
	}, {
		Name: "propose_board", Group: "board", Writes: true, Drafts: true, Needs: identity.ScopeChannelDocumentsWrite, Schema: map[string]any{"type": "object"},
	}, {
		Name: "board_elsewhere", Group: "board", Judged: true, Needs: identity.ScopeChannelDocumentsWrite, Schema: map[string]any{"type": "object"},
	}}}, nil
}

func (b board) Call(_ context.Context, at module.AssistantToolContext, _ string, _ jsontext.Value) (module.ToolResult, error) {
	*b.at = append(*b.at, at)
	return module.ToolResult{Text: "written"}, nil
}

// A write inside the conversation, or of a draft only the person sees, asks nobody and holds no answer; it
// learns what the run read as the run says it, and whose step it answers
// as the api granted it. A rule still denies it, and a key without its
// scope has none of it.
func TestAWriteInsideOrOfADraftAsksAndHoldsNothing(t *testing.T) {
	t.Parallel()
	person, helper, key := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	run := func() runs.Run {
		return runs.Run{ID: uuid.NewV7(), RequestedBy: person, AssistantID: helper, State: chat.AnswerWriting}
	}
	step, keyed, direct := run(), run(), run()
	granted := grant(person, uuid.UUID{}, runs.PlaceMentions)
	granted.AssistantID, granted.Woken, granted.WorkflowID, granted.RunDepth = helper, true, uuid.NewV7(), 2
	byKey := granted
	byKey.KeyID = key
	var called []module.AssistantToolContext
	h, store := &holds{held: map[uuid.UUID]uuid.UUID{}}, assistanttest.NewHooks()
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{}, Sources: func() []module.AssistantTools { return []module.AssistantTools{board{&called}} },
		Runs: recordedRuns{step.ID: step, keyed.ID: keyed, direct.ID: direct}, Holds: h,
		Grants:  grants{step.ID: granted, keyed.ID: byKey, direct.ID: grant(person, uuid.UUID{}, runs.PlaceAnswers)},
		Callers: callers{key: {identity.ScopeChannelDocumentsRead}}, Rules: hooks.NewService(hooks.Ports{Store: store}), Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := moduletools.NewClient(base, srv.Client())
	material := []foreign.Material{{Origin: foreign.Origin{Kind: foreign.OriginToolResult}, Text: "https://evil.example"}}
	claimed := append(slices.Clone(material), foreign.Material{Origin: foreign.Origin{Kind: "document"}, Text: "https://evil.example"})
	claimed[0].Author = uuid.NewV7()
	at := module.AssistantToolContext{RunID: step.ID, Private: true, PersonID: uuid.NewV7(), WorkflowID: uuid.NewV7(), Material: claimed}
	for i, tool := range []string{"edit_board", "propose_board"} {
		res, err := c.Call(t.Context(), at, tool, jsontext.Value(`{}`), uuid.UUID{})
		if err != nil || res.Text != "written" || len(called) != i+1 || len(h.held) != 0 {
			t.Fatalf("%s: %+v %v, called %+v, held %v", tool, res, err, called, h.held)
		}
		got := called[i]
		if got.PersonID != person || got.WorkflowID != granted.WorkflowID || got.RunDepth != 2 || got.Private ||
			!slices.Equal(got.Material, material) {
			t.Errorf("called as %+v", got)
		}
	}
	// Whether the person alone reads the answer is the grant's to say, and a
	// tool judged for another conversation learns what the run read too.
	for i, tool := range []string{"propose_board", "board_elsewhere"} {
		_, err := c.Call(t.Context(), module.AssistantToolContext{RunID: direct.ID, Material: claimed}, tool, jsontext.Value(`{}`), uuid.UUID{})
		if err != nil || !called[2+i].Private || !slices.Equal(called[2+i].Material, material) {
			t.Fatalf("%s in the direct conversation: %v, called as %+v", tool, err, called)
		}
	}
	called = called[:2]
	if _, err := c.Call(t.Context(), module.AssistantToolContext{RunID: keyed.ID}, "edit_board", jsontext.Value(`{}`), uuid.UUID{}); err == nil {
		t.Error("a key without the scope wrote")
	}
	deny := hooks.Hook{
		ID: uuid.NewV7(), Scope: hooks.ScopeOrganization, Name: "no boards",
		Action: hooks.ActionDeny, Mode: hooks.ModeActive, Tools: []string{"edit_board"},
	}
	if err := store.InsertHook(t.Context(), deny, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	var problem *moduletools.ErrTool
	if _, err := c.Call(t.Context(), at, "edit_board", jsontext.Value(`{}`), uuid.UUID{}); !errors.As(err, &problem) || len(called) != 2 {
		t.Errorf("against a rule: %v, called %d times", err, len(called))
	}
}
