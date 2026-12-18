// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the templates module's operations
// (api/modules/templates.yaml).
package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
)

// Handlers answer the templates fragment's operations (api.TemplatesOperations).
type Handlers struct {
	service *templates.Service
}

// NewHandlers answers through service.
func NewHandlers(service *templates.Service) *Handlers { return &Handlers{service: service} }

var _ api.TemplatesOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	if errors.Is(err, templates.ErrNotFound) {
		return http.StatusNotFound, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: none of the
// module's errors names more than its kind.
func Detail(error) bool { return false }

// ListAssistantTemplates implements api.TemplatesOperations.
func (h *Handlers) ListAssistantTemplates(ctx context.Context, _ api.ListAssistantTemplatesRequestObject) (api.ListAssistantTemplatesResponseObject, error) {
	list, err := h.service.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.AssistantTemplateSummary, len(list))
	for i, t := range list {
		items[i] = api.AssistantTemplateSummary{Id: t.ID, Version: t.Version, Source: api.AssistantTemplateSource(t.Source), Texts: toTexts(t.Texts)}
	}
	return api.ListAssistantTemplates200JSONResponse{Items: items}, nil
}

// GetAssistantTemplate implements api.TemplatesOperations.
func (h *Handlers) GetAssistantTemplate(ctx context.Context, r api.GetAssistantTemplateRequestObject) (api.GetAssistantTemplateResponseObject, error) {
	t, err := h.service.Get(ctx, r.TemplateId)
	if err != nil {
		return nil, err
	}
	var def api.AssistantTemplateDefinition
	if err := json.Unmarshal(t.Definition, &def); err != nil {
		return nil, fmt.Errorf("templates/httpapi: the definition of %s: %w", t.ID, err)
	}
	return api.GetAssistantTemplate200JSONResponse{
		Id: t.ID, Version: t.Version, Source: api.AssistantTemplateSource(t.Source), Definition: def,
	}, nil
}

// ValidateAssistantTemplate implements api.TemplatesOperations.
func (h *Handlers) ValidateAssistantTemplate(
	ctx context.Context, r api.ValidateAssistantTemplateRequestObject,
) (api.ValidateAssistantTemplateResponseObject, error) {
	raw, err := json.Marshal(r.Body.Definition)
	if err != nil {
		return nil, fmt.Errorf("templates/httpapi: the definition: %w", err)
	}
	problems, err := h.service.Validate(ctx, raw)
	if err != nil {
		return nil, err
	}
	out := make([]api.AssistantTemplateProblem, len(problems))
	for i, p := range problems {
		out[i] = api.AssistantTemplateProblem{Path: p.Path, Message: p.Message}
		// Both lists are strings; which one a code is in, the contract says.
		if err := out[i].Code.FromAssistantTemplateProblemCode(api.AssistantTemplateProblemCode(p.Code)); err != nil {
			return nil, fmt.Errorf("templates/httpapi: a problem's code: %w", err)
		}
		if len(p.Params) > 0 {
			out[i].Params = &p.Params
		}
	}
	return api.ValidateAssistantTemplate200JSONResponse{Valid: len(out) == 0, Problems: out}, nil
}

// toTexts are a template's texts by language, as the contract has them.
func toTexts(texts map[string]templates.Texts) api.AssistantTemplateTextsByLanguage {
	one := func(lang string) *api.AssistantTemplateTexts {
		t, ok := texts[lang]
		if !ok {
			return nil
		}
		labels := t.Parameters
		return &api.AssistantTemplateTexts{Title: t.Title, Summary: t.Summary, Parameters: &labels}
	}
	return api.AssistantTemplateTextsByLanguage{En: one("en"), De: one("de"), Es: one("es")}
}
