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
	"github.com/data-insights-ai/aiyori/internal/identity"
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
	// runtimes tell an external agent from no agent (Parts.Runtimes).
	runtimes identity.RuntimeTeller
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
	// Capabilities answers what a hosted agent can do (HostedCapabilities).
	Capabilities *capabilities.Service
	// Runtimes tell whether an id this module finds no assistant by is an
	// external agent the caller manages (identity's); nil: never.
	Runtimes identity.RuntimeTeller
}

// NewHandlers returns the handlers on the services.
func NewHandlers(service *assistant.Service, p Parts) *Handlers {
	return &Handlers{service: service, billing: p.Billing, skills: p.Skills, proposals: p.Proposals, hooks: p.Hooks,
		feedback: p.Feedback, events: p.Events, summaries: p.Summaries, tasks: p.Tasks, handbook: p.Handbook,
		review: p.Review, capabilities: p.Capabilities, runtimes: p.Runtimes}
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

// CreateHosted creates a hosted agent for the invocations module's
// createAgent (module.Agents): an admin the organization's, everyone
// their own, by this module's rules as createAssistant made them.
func (h *Handlers) CreateHosted(ctx context.Context, name string, owner api.AgentOwner, b api.HostedAgentSettings) (api.Assistant, error) {
	a, err := h.service.Create(ctx, assistant.NewAssistant{
		DisplayName: name, Initials: maybe.Value(b.Initials), Owner: assistant.Owner(owner),
		Provider: b.Provider, Model: b.Model, Instructions: maybe.Value(b.Instructions),
		Browser: maybe.Value(b.Browser), Workspace: maybe.Value(b.Workspace), Web: maybe.Value(b.Web),
		Connectors: fromLimit(maybe.Value(b.ConnectorLimit)),
	})
	if err != nil {
		return api.Assistant{}, err
	}
	return ToAssistant(a), nil
}

// ChangeHosted changes a hosted agent for updateAgent, by
// updateAssistant's rule.
func (h *Handlers) ChangeHosted(ctx context.Context, id uuid.UUID, b api.AssistantChange) (api.Assistant, error) {
	c := assistant.Change{
		Version:     maybe.Value(b.Version),
		DisplayName: b.DisplayName, Initials: b.Initials, Provider: b.Provider, Model: b.Model,
		Instructions: b.Instructions, Default: b.Default, Browser: b.Browser, Workspace: b.Workspace, Web: b.Web,
	}
	if b.ConnectorLimit != nil {
		c.Connectors = new(fromLimit(*b.ConnectorLimit))
	}
	a, err := h.service.Update(ctx, id, c)
	if err != nil {
		return api.Assistant{}, err
	}
	return ToAssistant(a), nil
}

// SetHostedDisabled disables or enables a hosted agent for disableAgent
// and enableAgent, by the rule of disableAssistant and enableAssistant.
func (h *Handlers) SetHostedDisabled(ctx context.Context, id uuid.UUID, disabled bool) (api.Assistant, error) {
	a, err := h.service.SetDisabled(ctx, id, disabled)
	if err != nil {
		return api.Assistant{}, err
	}
	return ToAssistant(a), nil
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

// ToAssistant is a hosted agent's settings as the contract has them.
func ToAssistant(a assistant.Assistant) api.Assistant {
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

// hosted is err of an operation only a hosted agent has (ADR 0040): an
// external agent the caller manages is identity.ErrWrongRuntime instead
// of not found; anyone else's and any other error stay as they are.
func (h *Handlers) hosted(ctx context.Context, agentID types.UUID, err error) error {
	return identity.OrWrongRuntime(ctx, h.runtimes, uuid.UUID(agentID), identity.RuntimeHosted, err, assistant.ErrNotFound)
}
