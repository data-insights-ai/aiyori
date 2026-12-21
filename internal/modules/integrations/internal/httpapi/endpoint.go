// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// Endpoint answers the module's signed routes (x-endpoints): an outside
// tool posts with a token alone, in the query (?token=) or the header
// X-Aiyori-Token, to an incoming webhook (postWebhookMessage) or to a
// workflow's webhook trigger (postWorkflowWebhook). Verify checks the
// token before the handler reads the body; the body is JSON whatever its
// type, as curl -d sends a form.
func Endpoint(s *webhooks.Service, message func(context.Context, chat.MessageView) api.Message) *module.Endpoint {
	return &module.Endpoint{
		Name: "an incoming webhook",
		Verify: func(r *http.Request) error {
			token := r.Header.Get("X-Aiyori-Token")
			if token == "" {
				token = r.URL.Query().Get("token")
			}
			if raw := r.PathValue("workflowId"); raw != "" {
				id, err := uuid.Parse(raw)
				if err != nil {
					return integrations.ErrBadToken
				}
				return s.VerifyWorkflowToken(r.Context(), id, token)
			}
			id, err := uuid.Parse(r.PathValue("webhookId"))
			if err != nil {
				return integrations.ErrBadToken
			}
			return s.VerifyToken(r.Context(), id, token)
		},
		Serve: func(c module.Calls) (http.Handler, error) {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serve(s, c, message, w, r) }), nil
		},
	}
}

// serve answers a verified request: a workflow's webhook keeps its body
// for its runs, an incoming webhook posts its message.
func serve(s *webhooks.Service, c module.Calls, message func(context.Context, chat.MessageView) api.Message, w http.ResponseWriter, r *http.Request) {
	if r.PathValue("workflowId") != "" {
		received(s, c, w, r, r.PathValue("workflowId"), nil)
		return
	}
	// A webhook the upgrade copied into a workflow (ADR 0037) keeps its URL
	// and token; its body goes to the workflow, checked as the message it
	// always was.
	copied, err := s.Copied(r.Context(), r.PathValue("webhookId"))
	if err != nil {
		c.Problem(w, r, err)
		return
	}
	if copied {
		received(s, c, w, r, r.PathValue("webhookId"), webhookMessage)
		return
	}
	m, err := post(s, r)
	if err != nil {
		c.Problem(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.MarshalWrite(w, message(r.Context(), m)) // the status is sent; a broken connection has no one to tell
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

// received keeps the body of a verified POST to a workflow's webhook
// trigger, a JSON object, and answers its id: the workflow's runs start
// from it after the response.
func received(s *webhooks.Service, c module.Calls, w http.ResponseWriter, r *http.Request, rawID string, check func([]byte) error) {
	id, err := uuid.Parse(rawID) // Verify parsed it
	if err != nil {
		c.Problem(w, r, integrations.ErrBadToken)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, integrations.MaxReceived+1))
	raw = bytes.TrimSpace(raw)
	if err == nil && len(raw) > integrations.MaxReceived {
		err = integrations.Invalid("body", fmt.Sprintf("at most %d bytes", integrations.MaxReceived))
	}
	if err == nil && (len(raw) == 0 || jsontext.Value(raw).Kind() != '{' || !jsontext.Value(raw).IsValid()) {
		err = integrations.Invalid("body", "a JSON object")
	}
	if err == nil && check != nil {
		err = check(raw)
	}
	if err != nil {
		c.Problem(w, r, err)
		return
	}
	got, err := s.ReceiveWorkflow(r.Context(), id, raw)
	if err != nil {
		c.Problem(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.MarshalWrite(w, api.WorkflowWebhookReceived{Id: types.UUID(got)}) // the status is sent; a broken connection has no one to tell
}

// webhookMessage checks a copied webhook's body as an incoming webhook
// takes it, so what was refused before is refused still.
func webhookMessage(raw []byte) error {
	var body api.WebhookMessage
	if err := json.Unmarshal(raw, &body, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("%w: body: not a webhook message: %w", integrations.ErrInvalidInput, err)
	}
	_, err := incoming(&body)
	return err
}
