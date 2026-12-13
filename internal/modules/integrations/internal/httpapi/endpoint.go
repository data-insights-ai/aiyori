// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// Endpoint answers postWebhookMessage, the module's signed route
// (x-endpoints): an outside tool posts with the webhook's token alone, in
// the query (?token=) or the header X-Aiyori-Token. Verify checks the
// token before the handler reads the message; its body is JSON whatever
// its type, as curl -d sends a form.
func Endpoint(s *webhooks.Service, message func(context.Context, chat.MessageView) api.Message) *module.Endpoint {
	return &module.Endpoint{
		Name: "an incoming webhook",
		Verify: func(r *http.Request) error {
			id, err := uuid.Parse(r.PathValue("webhookId"))
			if err != nil {
				return integrations.ErrBadToken
			}
			token := r.Header.Get("X-Aiyori-Token")
			if token == "" {
				token = r.URL.Query().Get("token")
			}
			return s.VerifyToken(r.Context(), id, token)
		},
		Serve: func(c module.Calls) (http.Handler, error) {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				m, err := post(s, r)
				if err != nil {
					c.Problem(w, r, err)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_ = json.MarshalWrite(w, message(r.Context(), m)) // the status is sent; a broken connection has no one to tell
			}), nil
		},
	}
}

// post reads the message of a verified request and posts it.
func post(s *webhooks.Service, r *http.Request) (chat.MessageView, error) {
	id, err := uuid.Parse(r.PathValue("webhookId")) // Verify parsed it
	if err != nil {
		return chat.MessageView{}, integrations.ErrBadToken
	}
	var body api.WebhookMessage
	if err := json.UnmarshalRead(r.Body, &body, json.RejectUnknownMembers(true)); err != nil {
		return chat.MessageView{}, fmt.Errorf("%w: body: not a webhook message: %w", integrations.ErrInvalidInput, err)
	}
	in, err := incoming(&body)
	if err != nil {
		return chat.MessageView{}, err
	}
	return s.Receive(r.Context(), id, in)
}
