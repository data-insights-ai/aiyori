// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the templates module's operations
// (api/modules/templates.yaml).
package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
)

// Handlers answer the templates fragment's operations (api.TemplatesOperations).
type Handlers struct {
	service  *templates.Service
	applying *applying.Service
	invites  Invites
	logger   *slog.Logger
}

// NewHandlers answers through service and, for previewing and applying,
// through applying; invites shows a guest's invitation as createInvites
// does (module.Core.InviteResult).
func NewHandlers(service *templates.Service, applying *applying.Service, invites Invites, logger *slog.Logger) *Handlers {
	return &Handlers{service: service, applying: applying, invites: invites, logger: logger}
}

// Invites shows an invitation's outcome; its error is no refusal.
type Invites func(context.Context, invitations.InviteResult) (api.InviteResult, error)

var _ api.TemplatesOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status. A part's error
// (templates.PartError) has the status of the part's operation, which
// that operation's owner gives.
func Status(err error) (int, bool) {
	var part *templates.PartError
	switch {
	case errors.As(err, &part):
		return 0, false
	case errors.Is(err, templates.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, templates.ErrStale):
		return http.StatusConflict, true
	case errors.Is(err, templates.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: a part's error
// names the part and what was undone, never its operation's text, and so
// does that of an undone request; a stale template and invalid input name a field.
func Detail(err error) bool {
	var part *templates.PartError
	var undone *templates.UndoneError
	return errors.As(err, &part) || errors.As(err, &undone) || errors.Is(err, templates.ErrStale) || errors.Is(err, templates.ErrInvalidInput)
}

// ListAgentTemplates implements api.TemplatesOperations.
func (h *Handlers) ListAgentTemplates(ctx context.Context, _ api.ListAgentTemplatesRequestObject) (api.ListAgentTemplatesResponseObject, error) {
	list, err := h.service.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.AgentTemplateSummary, len(list))
	for i, t := range list {
		items[i] = api.AgentTemplateSummary{Id: t.ID, Version: t.Version, Source: api.AgentTemplateSource(t.Source), Texts: toTexts(t.Texts)}
	}
	return api.ListAgentTemplates200JSONResponse{Items: items}, nil
}

// GetAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) GetAgentTemplate(ctx context.Context, r api.GetAgentTemplateRequestObject) (api.GetAgentTemplateResponseObject, error) {
	t, err := h.service.Get(ctx, r.TemplateId)
	if err != nil {
		return nil, err
	}
	var def api.AgentTemplateDefinition
	if err := json.Unmarshal(t.Definition, &def); err != nil {
		return nil, fmt.Errorf("templates/httpapi: the definition of %s: %w", t.ID, err)
	}
	return api.GetAgentTemplate200JSONResponse{
		Id: t.ID, Version: t.Version, Source: api.AgentTemplateSource(t.Source), Definition: def,
	}, nil
}

// ValidateAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) ValidateAgentTemplate(
	ctx context.Context, r api.ValidateAgentTemplateRequestObject,
) (api.ValidateAgentTemplateResponseObject, error) {
	raw, err := json.Marshal(r.Body.Definition)
	if err != nil {
		return nil, fmt.Errorf("templates/httpapi: the definition: %w", err)
	}
	problems, err := h.service.Validate(ctx, raw)
	if err != nil {
		return nil, err
	}
	out, err := toProblems(problems)
	if err != nil {
		return nil, err
	}
	return api.ValidateAgentTemplate200JSONResponse{Valid: len(out) == 0, Problems: out}, nil
}

// toTexts are a template's texts by language, as the contract has them.
func toTexts(texts map[string]templates.Texts) api.AgentTemplateTextsByLanguage {
	one := func(lang string) *api.AgentTemplateTexts {
		t, ok := texts[lang]
		if !ok {
			return nil
		}
		labels := t.Parameters
		return &api.AgentTemplateTexts{Title: t.Title, Summary: t.Summary, Parameters: &labels}
	}
	return api.AgentTemplateTextsByLanguage{En: one("en"), De: one("de"), Es: one("es")}
}
