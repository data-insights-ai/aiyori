// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
)

// translator starts every translation as the answer it holds.
type translator struct {
	got  assistant.TranslationRequest
	with assistant.Translation
}

func (t *translator) Translate(_ context.Context, req assistant.TranslationRequest) (assistant.Translation, error) {
	t.got = req
	return t.with, nil
}

// translateMessage starts a translation with the body's language and
// thread, names its answer, and the answer reads back marked as a machine
// translation of that message.
func TestAMessageIsTranslatedThroughTheAPI(t *testing.T) {
	caller, messageID := uuid.NewV7(), uuid.NewV7()
	answer := assistant.CommandAnswer{
		ID: uuid.NewV7(), AssistantID: uuid.NewV7(), OwnerID: caller, State: chat.AnswerDone, Markdown: "The release is on Friday.",
		Request: assistant.CommandRequest{Name: "translate", Arguments: "en", MessageID: messageID},
	}
	answers := assistanttest.NewAnswers(time.Minute, time.Now)
	if err := answers.PutAnswer(t.Context(), answer); err != nil {
		t.Fatal(err)
	}
	tr := &translator{with: assistant.Translation{AssistantID: answer.AssistantID, AnswerID: answer.ID}}
	service := assistant.NewService(assistanttest.NewStore(), nil, assistanttest.TestModels, nil,
		assistant.WithCommandAnswers(answers), assistant.WithTranslator(tr))
	h := serveAs(t, service, caller)
	translate := func(body map[string]any) api.TranslationResult {
		rec := do(t, h, http.MethodPost, "/messages/"+messageID.String()+"/translations", body)
		return decode[api.TranslationResult](t, rec, http.StatusOK)
	}
	started := translate(map[string]any{"language": "en"})
	if started.AnswerId == nil || uuid.UUID(*started.AnswerId) != answer.ID || started.Problem != nil ||
		tr.got != (assistant.TranslationRequest{MessageID: messageID, Language: "en"}) {
		t.Errorf("started %+v from %+v", started, tr.got)
	}
	got := decode[api.CommandAnswer](t, do(t, h, http.MethodGet, "/command-answers/"+answer.ID.String(), nil), http.StatusOK)
	want := api.MachineTranslation{MessageId: types.UUID(messageID), Language: "en"}
	if got.Translation == nil || *got.Translation != want || got.Markdown != answer.Markdown {
		t.Errorf("answer %+v", got)
	}
	tr.with = assistant.Translation{Problem: "noAssistant"}
	refused := translate(map[string]any{"language": "de", "thread": true})
	if refused.Problem == nil || *refused.Problem != api.CommandProblemNoAssistant || refused.AnswerId != nil || refused.AssistantId != nil || !tr.got.Thread {
		t.Errorf("refused %+v from %+v", refused, tr.got)
	}
}
