// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the assistant operations of api/openapi.yaml
// (tag "assistant", with the rule hooks and confirmations, the event rules and the
// feedback on answers), "billing" and "skill" by calling the
// assistant, hooks, feedback, billing, skills and handbook services.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/capabilities"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/handbook"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

// Handlers implements the assistant, billing and skill parts
// of api.StrictServerInterface.
type Handlers struct {
	service   *assistant.Service
	billing   *billing.Service
	skills    *skills.Service
	proposals *proposals.Service
	hooks     *hooks.Service
	feedback  *feedback.Service
	events    *rules.Service
	summaries *summaries.Service
	tasks     *tasks.Service
	handbook  *handbook.Service
	review    *review.Service
	// capabilities answers what an assistant can do.
	capabilities *capabilities.Service
}

// Parts are the module's services besides the root one; a test leaves
// out what it does not call.
type Parts struct {
	Billing   *billing.Service
	Skills    *skills.Service
	Proposals *proposals.Service
	Hooks     *hooks.Service
	Feedback  *feedback.Service
	Events    *rules.Service
	Summaries *summaries.Service
	Tasks     *tasks.Service
	Handbook  *handbook.Service
	Review    *review.Service
	// Capabilities answers getAssistantCapabilities.
	Capabilities *capabilities.Service
}

// NewHandlers returns the handlers on the services.
func NewHandlers(service *assistant.Service, p Parts) *Handlers {
	return &Handlers{service: service, billing: p.Billing, skills: p.Skills, proposals: p.Proposals, hooks: p.Hooks,
		feedback: p.Feedback, events: p.Events, summaries: p.Summaries, tasks: p.Tasks, handbook: p.Handbook, review: p.Review, capabilities: p.Capabilities}
}

// Status maps an assistant error to its HTTP status; false for any other
// error (identity's errors are mapped by identity's adapter).
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, assistant.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, assistant.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, assistant.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, assistant.ErrConflict):
		return http.StatusConflict, true
	case errors.Is(err, assistant.ErrRateLimited):
		return http.StatusTooManyRequests, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, the version that is no longer current or the limit reached.
func Detail(err error) bool {
	return errors.Is(err, assistant.ErrInvalidInput) || errors.Is(err, assistant.ErrConflict) || errors.Is(err, assistant.ErrRateLimited)
}

// ListAssistants implements api.StrictServerInterface.
func (h *Handlers) ListAssistants(ctx context.Context, _ api.ListAssistantsRequestObject) (api.ListAssistantsResponseObject, error) {
	all, err := h.service.Assistants(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.Assistant, len(all))
	for i, a := range all {
		items[i] = toAssistant(a)
	}
	return api.ListAssistants200JSONResponse{Items: items}, nil
}

// CreateAssistant implements api.StrictServerInterface.
func (h *Handlers) CreateAssistant(ctx context.Context, r api.CreateAssistantRequestObject) (api.CreateAssistantResponseObject, error) {
	b := r.Body
	a, err := h.service.Create(ctx, assistant.NewAssistant{
		DisplayName: b.DisplayName, Initials: maybe.Value(b.Initials), Owner: assistant.Owner(b.Owner),
		Provider: b.Provider, Model: b.Model, Instructions: maybe.Value(b.Instructions),
		Browser: maybe.Value(b.Browser), Workspace: maybe.Value(b.Workspace), Web: maybe.Value(b.Web),
		Connectors: fromLimit(maybe.Value(b.ConnectorLimit)),
	})
	if err != nil {
		return nil, err
	}
	return api.CreateAssistant201JSONResponse(toAssistant(a)), nil
}

// GetAssistant implements api.StrictServerInterface.
func (h *Handlers) GetAssistant(ctx context.Context, r api.GetAssistantRequestObject) (api.GetAssistantResponseObject, error) {
	a, err := h.service.Assistant(ctx, uuid.UUID(r.AssistantId))
	if err != nil {
		return nil, err
	}
	return api.GetAssistant200JSONResponse(toAssistant(a)), nil
}

// UpdateAssistant implements api.StrictServerInterface.
func (h *Handlers) UpdateAssistant(ctx context.Context, r api.UpdateAssistantRequestObject) (api.UpdateAssistantResponseObject, error) {
	b := r.Body
	var version int
	if b.Version != nil {
		version = *b.Version
	}
	c := assistant.Change{
		Version:     version,
		DisplayName: b.DisplayName, Initials: b.Initials, Provider: b.Provider, Model: b.Model,
		Instructions: b.Instructions, Default: b.Default, Browser: b.Browser, Workspace: b.Workspace, Web: b.Web,
	}
	if b.ConnectorLimit != nil {
		c.Connectors = new(fromLimit(*b.ConnectorLimit))
	}
	a, err := h.service.Update(ctx, uuid.UUID(r.AssistantId), c)
	if err != nil {
		return nil, err
	}
	return api.UpdateAssistant200JSONResponse(toAssistant(a)), nil
}

// DisableAssistant implements api.StrictServerInterface.
func (h *Handlers) DisableAssistant(ctx context.Context, r api.DisableAssistantRequestObject) (api.DisableAssistantResponseObject, error) {
	a, err := h.service.SetDisabled(ctx, uuid.UUID(r.AssistantId), true)
	if err != nil {
		return nil, err
	}
	return api.DisableAssistant200JSONResponse(toAssistant(a)), nil
}

// EnableAssistant implements api.StrictServerInterface.
func (h *Handlers) EnableAssistant(ctx context.Context, r api.EnableAssistantRequestObject) (api.EnableAssistantResponseObject, error) {
	a, err := h.service.SetDisabled(ctx, uuid.UUID(r.AssistantId), false)
	if err != nil {
		return nil, err
	}
	return api.EnableAssistant200JSONResponse(toAssistant(a)), nil
}

// ListAssistantModels implements api.StrictServerInterface.
func (h *Handlers) ListAssistantModels(ctx context.Context, r api.ListAssistantModelsRequestObject) (api.ListAssistantModelsResponseObject, error) {
	models, err := h.service.Models(ctx, r.Params.Purpose != nil && *r.Params.Purpose == api.ListAssistantModelsParamsPurposeSearch)
	if err != nil {
		return nil, err
	}
	items := make([]api.AssistantModel, len(models))
	for i, m := range models {
		items[i] = api.AssistantModel{Provider: m.Provider, Id: m.ID, Label: m.Label, Priced: m.Priced, Keyed: m.Keyed}
	}
	return api.ListAssistantModels200JSONResponse{Items: items}, nil
}

// GetAssistantInstructions implements api.StrictServerInterface.
func (h *Handlers) GetAssistantInstructions(
	ctx context.Context, _ api.GetAssistantInstructionsRequestObject,
) (api.GetAssistantInstructionsResponseObject, error) {
	text, err := h.service.OrganizationInstructions(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetAssistantInstructions200JSONResponse{Instructions: text}, nil
}

// SetAssistantInstructions implements api.StrictServerInterface.
func (h *Handlers) SetAssistantInstructions(
	ctx context.Context, r api.SetAssistantInstructionsRequestObject,
) (api.SetAssistantInstructionsResponseObject, error) {
	text, err := h.service.SetOrganizationInstructions(ctx, r.Body.Instructions)
	if err != nil {
		return nil, err
	}
	return api.SetAssistantInstructions200JSONResponse{Instructions: text}, nil
}

func toAssistant(a assistant.Assistant) api.Assistant {
	return api.Assistant{
		Id: types.UUID(a.ID), DisplayName: a.DisplayName, Initials: a.Initials, OwnerId: (*types.UUID)(a.OwnerID),
		Provider: a.Provider, Model: a.Model, Instructions: a.Instructions, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt, Disabled: a.Disabled, Version: a.Version,
		Default: a.Default, Browser: a.Browser, Workspace: a.Workspace, Web: a.Web, ConnectorLimit: toLimit(a.Connectors),
	}
}

// fromLimit is a request's limit: its connectors count only while limited.
func fromLimit(l api.AssistantConnectorLimit) assistant.ConnectorLimit {
	if !l.Limited {
		return assistant.ConnectorLimit{}
	}
	ids := make([]uuid.UUID, len(l.Connectors))
	for i, id := range l.Connectors {
		ids[i] = uuid.UUID(id)
	}
	return assistant.ConnectorLimit{Limited: true, Connectors: ids}
}

func toLimit(l assistant.ConnectorLimit) api.AssistantConnectorLimit {
	ids := make([]types.UUID, len(l.Connectors))
	for i, id := range l.Connectors {
		ids[i] = types.UUID(id)
	}
	return api.AssistantConnectorLimit{Limited: l.Limited, Connectors: ids}
}

// mapped is each of in through to.
func mapped[T, U any](in []T, to func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = to(v)
	}
	return out
}
