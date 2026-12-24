// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the workflows module's operations
// (api/modules/workflows.yaml) and writes its part of a person's export.
package httpapi

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/upkeep"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Handlers answer the workflows fragment's operations (api.WorkflowsOperations).
type Handlers struct {
	service *workflows.Service
	runs    *runs.Service
	upkeep  *upkeep.Service
}

// NewHandlers answers through service, for the runs through runs and for
// a channel's upkeep through upkeep.
func NewHandlers(service *workflows.Service, runs *runs.Service, upkeep *upkeep.Service) *Handlers {
	return &Handlers{service: service, runs: runs, upkeep: upkeep}
}

var _ api.WorkflowsOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, workflows.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, workflows.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, workflows.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, workflows.ErrConflict):
		return http.StatusConflict, true
	}
	return 0, false
}

// Types are the problem types of the module's own (module.Provides.Types).
var Types = []api.ProblemType{api.ProblemNameTaken, api.ProblemVersionStale}

// Type names the conflicts a client acts on in ways of their own: a
// taken name (ask for another, keep the draft) and a stale version (read
// it again).
func Type(err error) (api.ProblemType, bool) {
	switch {
	case errors.Is(err, workflows.ErrNameTaken):
		return api.ProblemNameTaken, true
	case errors.Is(err, workflows.ErrStale):
		return api.ProblemVersionStale, true
	}
	return api.ProblemType{}, false
}

// toProblems are problems as the contract carries them: the code and
// params for a client's own language, the message for everyone else.
func toProblems(problems []workflows.Problem) []api.WorkflowProblem {
	out := make([]api.WorkflowProblem, len(problems))
	for i, p := range problems {
		out[i] = api.WorkflowProblem{Path: p.Path, Code: api.WorkflowProblemCode(p.Code), Message: p.Message}
		if len(p.Params) > 0 {
			out[i].Params = &p.Params
		}
	}
	return out
}

// Detail reports whether err's text may go to the client: it names a
// field and what it must be, a bound or the version that clashed, never
// a stored value.
func Detail(err error) bool {
	return errors.Is(err, workflows.ErrInvalidInput) || errors.Is(err, workflows.ErrConflict) || errors.Is(err, workflows.ErrForbidden)
}

// ListWorkflowKinds implements api.WorkflowsOperations.
func (h *Handlers) ListWorkflowKinds(context.Context, api.ListWorkflowKindsRequestObject) (api.ListWorkflowKindsResponseObject, error) {
	triggers, steps := h.service.Kinds()
	items := append(toKinds(triggers, api.WorkflowKindRoleTrigger), toKinds(steps, api.WorkflowKindRoleStep)...)
	return api.ListWorkflowKinds200JSONResponse{Items: items}, nil
}

// ListWorkflows implements api.WorkflowsOperations.
// Without a channel it pages through the workspace's workflows for
// admins, with the opaque cursor ListAll seals.
func (h *Handlers) ListWorkflows(ctx context.Context, r api.ListWorkflowsRequestObject) (api.ListWorkflowsResponseObject, error) {
	var (
		list []workflows.Workflow
		next string
		err  error
	)
	cursor, limit := deref(r.Params.Cursor), paging.Limit(deref(r.Params.Limit))
	switch {
	case r.Params.ChannelId != nil:
		list, err = h.service.List(ctx, uuid.UUID(*r.Params.ChannelId))
	case deref(r.Params.Scope) == api.WorkflowScopePerson:
		list, err = h.service.ListOwn(ctx)
	case deref(r.Params.Scope) == api.WorkflowScopeWorkspace:
		list, next, err = h.service.ListWorkspace(ctx, cursor, limit)
	case deref(r.Params.Scope) == api.WorkflowScopeChannel:
		list, next, err = h.service.ListChannels(ctx, cursor, limit)
	default:
		list, next, err = h.service.ListAll(ctx, cursor, limit)
	}
	if err != nil {
		return nil, err
	}
	items := make([]api.Workflow, 0, len(list))
	for _, w := range list {
		out, err := toWorkflow(w)
		if err != nil {
			return nil, err
		}
		items = append(items, out)
	}
	out := api.ListWorkflows200JSONResponse{Items: items}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}

// deref is the value p points to, or its zero value.
func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// CreateWorkflow implements api.WorkflowsOperations.
func (h *Handlers) CreateWorkflow(ctx context.Context, r api.CreateWorkflowRequestObject) (api.CreateWorkflowResponseObject, error) {
	in, err := toRequest(*r.Body)
	if err != nil {
		return nil, err
	}
	w, err := h.created(ctx, in, deref(r.Body.Draft))
	if err != nil {
		return nil, err
	}
	out, err := toWorkflow(w)
	return api.CreateWorkflow201JSONResponse(out), err
}

// ValidateWorkflow implements api.WorkflowsOperations.
func (h *Handlers) ValidateWorkflow(ctx context.Context, r api.ValidateWorkflowRequestObject) (api.ValidateWorkflowResponseObject, error) {
	in, err := toRequest(*r.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.service.Validate(ctx, in)
	if err != nil {
		return nil, err
	}
	out := api.ValidateWorkflow200JSONResponse{
		Valid: len(v.Problems) == 0, Problems: toProblems(v.Problems),
		Places: make([]types.UUID, len(v.Places)), Payers: make([]api.WorkflowPayer, len(v.Payers)),
		Allowed: toAllowance(v.Allowed),
	}
	for i, id := range v.Places {
		out.Places[i] = types.UUID(id)
	}
	for i, p := range v.Payers {
		out.Payers[i] = api.WorkflowPayer{
			StepId: p.StepID, Side: api.WorkflowPayerSide(p.Side), ChannelId: optionalID(p.ChannelID), LabelId: optionalID(p.LabelID),
		}
	}
	if len(v.Examples) > 0 {
		examples := make([]api.WorkflowExample, len(v.Examples))
		for i, e := range v.Examples {
			examples[i] = api.WorkflowExample{Path: e.Path, Type: api.WorkflowExampleType(e.Type), Label: e.Label}
		}
		out.Examples = &examples
	}
	return out, nil
}

// GetWorkflow implements api.WorkflowsOperations.
func (h *Handlers) GetWorkflow(ctx context.Context, r api.GetWorkflowRequestObject) (api.GetWorkflowResponseObject, error) {
	w, err := h.service.Get(ctx, uuid.UUID(r.WorkflowId))
	if err != nil {
		return nil, err
	}
	out, err := toWorkflow(w)
	return api.GetWorkflow200JSONResponse(out), err
}

// UpdateWorkflow implements api.WorkflowsOperations.
func (h *Handlers) UpdateWorkflow(ctx context.Context, r api.UpdateWorkflowRequestObject) (api.UpdateWorkflowResponseObject, error) {
	ch := workflows.Change{Version: r.Body.Version, Name: r.Body.Name, Enabled: r.Body.Enabled, Autonomy: (*identity.Autonomy)(r.Body.Autonomy)}
	if r.Body.Definition != nil {
		raw, err := json.Marshal(r.Body.Definition)
		if err != nil {
			return nil, fmt.Errorf("%w: definition: %w", workflows.ErrInvalidInput, err)
		}
		ch.Definition = raw
	}
	w, err := h.service.Update(ctx, uuid.UUID(r.WorkflowId), ch)
	if err != nil {
		return nil, err
	}
	out, err := toWorkflow(w)
	return api.UpdateWorkflow200JSONResponse(out), err
}

// DeleteWorkflow implements api.WorkflowsOperations.
func (h *Handlers) DeleteWorkflow(ctx context.Context, r api.DeleteWorkflowRequestObject) (api.DeleteWorkflowResponseObject, error) {
	if err := h.service.Delete(ctx, uuid.UUID(r.WorkflowId)); err != nil {
		return nil, err
	}
	return api.DeleteWorkflow204Response{}, nil
}

// ResumeWorkflow implements api.WorkflowsOperations.
func (h *Handlers) ResumeWorkflow(ctx context.Context, r api.ResumeWorkflowRequestObject) (api.ResumeWorkflowResponseObject, error) {
	if r.Body == nil {
		return nil, fmt.Errorf("%w: channelId: is needed", workflows.ErrInvalidInput)
	}
	w, err := h.service.ResumeIn(ctx, uuid.UUID(r.WorkflowId), uuid.UUID(r.Body.ChannelId))
	if err != nil {
		return nil, err
	}
	out, err := toWorkflow(w)
	if err != nil {
		return nil, err
	}
	return api.ResumeWorkflow200JSONResponse(out), nil
}

// ListWorkflowVersions implements api.WorkflowsOperations. The cursor is
// the number of the last version of the page before.
func (h *Handlers) ListWorkflowVersions(ctx context.Context, r api.ListWorkflowVersionsRequestObject) (api.ListWorkflowVersionsResponseObject, error) {
	before := 0
	if c := r.Params.Cursor; c != nil && *c != "" {
		n, err := strconv.Atoi(*c)
		if err != nil || n < 2 {
			return nil, fmt.Errorf("%w: cursor: a cursor of this list", workflows.ErrInvalidInput)
		}
		before = n
	}
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	limit = paging.Limit(limit)
	versions, next, err := h.service.Versions(ctx, uuid.UUID(r.WorkflowId), before, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListWorkflowVersions200JSONResponse{Items: make([]api.WorkflowVersion, len(versions))}
	for i, v := range versions {
		def, err := toDefinition(v.Definition)
		if err != nil {
			return nil, err
		}
		out.Items[i] = api.WorkflowVersion{Version: v.Number, Definition: def, CreatedBy: optionalID(v.CreatedBy), CreatedAt: v.CreatedAt}
	}
	if next > 0 {
		out.NextCursor = new(strconv.Itoa(next))
	}
	return out, nil
}

func toRequest(b api.WorkflowRequest) (workflows.Request, error) {
	raw, err := json.Marshal(b.Definition)
	if err != nil {
		return workflows.Request{}, fmt.Errorf("%w: definition: %w", workflows.ErrInvalidInput, err)
	}
	return workflows.Request{
		Scope: workflows.Scope(b.Scope), ChannelID: idOf(b.ChannelId), LabelID: idOf(b.LabelId), Name: b.Name, Enabled: b.Enabled,
		Definition: raw,
	}, nil
}

// idOf is an optional id, zero when absent.
func idOf(id *types.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return uuid.UUID(*id)
}

func toWorkflow(w workflows.Workflow) (api.Workflow, error) {
	def, err := toDefinition(w.Definition)
	return api.Workflow{
		Id: types.UUID(w.ID), Scope: api.WorkflowScope(w.Scope), ChannelId: optionalID(w.ChannelID), LabelId: optionalID(w.LabelID),
		OwnerId: optionalID(w.OwnerID),
		Name:    w.Name, Enabled: w.Enabled, Version: w.Version, Definition: def, Manageable: w.Manageable,
		PausedReason: optionalText(w.PausedReason), Autonomy: api.Autonomy(cmp.Or(w.Autonomy, identity.AutonomyAct)), CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
		PausedChannels: optionalCount(w.PausedChannels), CommandTakenIn: optionalCount(w.CommandTakenIn), Pauses: toPauses(w.Pauses),
		CommandShadowed: optionalTrue(w.CommandShadowed), BuiltIn: (*api.WorkflowBuiltIn)(optionalText(w.BuiltIn)),
		Proposal: toProposal(w.Proposal),
	}, err
}

// toPauses are a workspace workflow's pauses in one channel, absent when
// there is none.
func toPauses(in []workflows.ChannelPause) *[]api.WorkflowPause {
	if len(in) == 0 {
		return nil
	}
	out := make([]api.WorkflowPause, len(in))
	for i, p := range in {
		out[i] = api.WorkflowPause{ChannelId: types.UUID(p.ChannelID), Reason: p.Reason, PausedAt: p.PausedAt}
	}
	return &out
}

// optionalTrue is b when it is true, absent otherwise.
func optionalTrue(b bool) *bool {
	if !b {
		return nil
	}
	return &b
}

// optionalCount is n, absent when zero.
func optionalCount(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

// toDefinition reads a stored definition into the contract's shape; it
// was checked when it was written.
func toDefinition(raw []byte) (api.WorkflowDefinition, error) {
	var def api.WorkflowDefinition
	if err := json.Unmarshal(raw, &def); err != nil {
		return api.WorkflowDefinition{}, fmt.Errorf("workflows/httpapi: a stored definition: %w", err)
	}
	return def, nil
}

func toKinds(in []workflows.Kind, role api.WorkflowKindRole) []api.WorkflowKind {
	out := make([]api.WorkflowKind, len(in))
	for i, k := range in {
		out[i] = api.WorkflowKind{Kind: k.Kind, Role: role, Fields: k.Fields, Results: k.Results}
	}
	return out
}

func optionalID(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}
