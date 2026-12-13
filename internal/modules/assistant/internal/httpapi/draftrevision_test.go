// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
)

// reviser starts every revision as the revision it holds.
type reviser struct {
	got  assistant.DraftRevisionRequest
	with assistant.DraftRevision
}

func (r *reviser) Revise(_ context.Context, req assistant.DraftRevisionRequest) (assistant.DraftRevision, error) {
	r.got = req
	return r.with, nil
}

// reviseDraft hands the body's draft, preset, language, instruction,
// assistant, thread and context to the service and names the answer that
// streams, or the problem why there is none.
func TestADraftIsRevisedThroughTheAPI(t *testing.T) {
	caller, channelID, root, helper, answerID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	r := &reviser{with: assistant.DraftRevision{AssistantID: helper, AnswerID: answerID}}
	service := assistant.NewService(assistanttest.NewStore(), nil, assistanttest.TestModels, nil, assistant.WithReviser(r))
	h := serveAs(t, service, caller)
	path := "/channels/" + channelID.String() + "/draft-revisions"
	started := decode[api.DraftRevisionResult](t, do(t, h, http.MethodPost, path, map[string]any{
		"draft": "hi all", "preset": "translate", "language": "de", "instruction": "keep it short",
		"assistantId": helper.String(), "threadRootId": root.String(), "context": []string{"conversation"},
	}), http.StatusOK)
	want := assistant.DraftAsk{
		Text: "hi all", Preset: assistant.DraftTranslate, Language: "de", Instruction: "keep it short",
		Context: []assistant.DraftContext{assistant.DraftConversation},
	}
	if started.AnswerId == nil || uuid.UUID(*started.AnswerId) != answerID || started.Problem != nil ||
		r.got.ChannelID != channelID || r.got.ThreadRootID != root || r.got.AssistantID != helper ||
		r.got.Ask.Text != want.Text || r.got.Ask.Preset != want.Preset || r.got.Ask.Language != want.Language ||
		r.got.Ask.Instruction != want.Instruction || !slices.Equal(r.got.Ask.Context, want.Context) {
		t.Errorf("started %+v from %+v", started, r.got)
	}
	r.with = assistant.DraftRevision{Problem: "noAssistant"}
	refused := decode[api.DraftRevisionResult](t, do(t, h, http.MethodPost, path, map[string]any{"draft": "hi", "preset": "shorter"}), http.StatusOK)
	if refused.Problem == nil || *refused.Problem != api.CommandProblemNoAssistant || refused.AnswerId != nil || refused.AssistantId != nil {
		t.Errorf("refused %+v", refused)
	}
}
