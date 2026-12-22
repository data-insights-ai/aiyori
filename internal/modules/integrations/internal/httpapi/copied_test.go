// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/httpapi"
)

// answers is the workflows module answering a copied webhook's request.
type answers struct {
	m   chat.MessageView
	err error
}

func (a answers) PostCopied(context.Context, uuid.UUID, []byte, integrations.CopiedPost) (chat.MessageView, error) {
	return a.m, a.err
}

// A retry of a copied webhook's request whose run went on without it gets
// the problems the Idempotency-Key promises: 422 for another body, 410
// with the message's id once that message was edited or deleted.
func TestACopiedWebhooksRetryGetsTheKeysProblems(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	hook := h.Webhook(alice, c.ID, integrationstest.NewWebhook{Kind: integrations.KindIncoming, Name: "Builds"})
	if err := h.MarkCopied(hook.ID); err != nil {
		t.Fatal(err)
	}
	message := func(context.Context, chat.MessageView) api.Message { return api.Message{} }
	handler, err := httpapi.Endpoint(h.Webhooks, message).Serve(module.Calls{
		Problem: func(_ http.ResponseWriter, _ *http.Request, err error) { t.Errorf("unexpected: %v", err) },
	})
	if err != nil {
		t.Fatal(err)
	}
	id, at := uuid.NewV7(), time.Now()
	for _, c := range []struct {
		answer answers
		status int
		want   []string
	}{
		{answers{err: integrations.ErrKeyReused}, http.StatusUnprocessableEntity, []string{"#idempotency-key-reused"}},
		{answers{m: chat.MessageView{ID: id, EditedAt: &at}}, http.StatusGone, []string{"#message-edited", id.String()}},
		{answers{m: chat.MessageView{ID: id, EditedAt: &at, DeletedAt: &at}}, http.StatusGone, []string{"#message-deleted", id.String()}},
	} {
		h.Service.UseWorkflowPosts(c.answer)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, api.BasePath+"/hooks/"+hook.ID.String(), strings.NewReader(`{"text":"built"}`))
		r.SetPathValue("webhookId", hook.ID.String())
		rec := httptest.NewRecorder()
		apitest.Validated(t, handler, api.BasePath).ServeHTTP(rec, r)
		if rec.Code != c.status {
			t.Errorf("%+v: %d %s, want %d", c.answer, rec.Code, rec.Body, c.status)
		}
		for _, want := range c.want {
			if !strings.Contains(rec.Body.String(), want) {
				t.Errorf("%d %s, want %q in it", rec.Code, rec.Body, want)
			}
		}
	}
}
