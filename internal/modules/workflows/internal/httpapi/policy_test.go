// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// policyHandlers answer as an admin on an empty store.
func policyHandlers() (*Handlers, context.Context) {
	s := workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}, Audit: &audittest.Recorder{}})
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	return NewHandlers(s, nil, nil), admin
}

var defaultLimits = api.WorkflowLimits{
	WorkflowsPerChannel: 50, RunsPerHour: 120, RunsAtOnce: 10, FailuresBeforePause: 5, RunDepth: 3,
	StepsPerDefinition: 100, BranchesPerParallel: 5, MinIntervalMinutes: 5, DataPerRun: 1 << 20,
}

func change(version int, kinds *[]string, limits api.WorkflowLimits) api.SetWorkflowPolicyRequestObject {
	return api.SetWorkflowPolicyRequestObject{Body: &api.WorkflowPolicyChange{
		Version: version, Creators: api.WorkflowCreatorsManagers, StepKinds: kinds, Limits: limits,
	}}
}

// stepKinds absent is every kind and [] none, both ways; the admin's
// answer carries the ceilings and who set it.
func TestThePolicysStepKindsKeepAbsentApartFromNone(t *testing.T) {
	h, admin := policyHandlers()
	answer, err := h.SetWorkflowPolicy(admin, change(0, nil, defaultLimits))
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, answer)
	every := answer.(api.SetWorkflowPolicy200JSONResponse)
	if every.StepKinds != nil || every.Version != 1 || every.UpdatedBy == nil || every.UpdatedAt == nil {
		t.Errorf("every kind: %+v", every)
	}
	ceilings := toLimits(workflows.DefaultCeilings)
	if every.Ceilings != ceilings {
		t.Errorf("ceilings %+v; want %+v", every.Ceilings, ceilings)
	}
	answer, err = h.SetWorkflowPolicy(admin, change(1, &[]string{}, defaultLimits))
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, answer)
	read, err := h.GetWorkflowPolicy(admin, api.GetWorkflowPolicyRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, read)
	none := read.(api.GetWorkflowPolicy200JSONResponse)
	if none.StepKinds == nil || len(*none.StepKinds) != 0 || none.Version != 2 || none.Ceilings != ceilings {
		t.Errorf("no kind: %+v", none)
	}
}

// A change from a version no longer stored is 409; a limit past its
// ceiling 422, with the field named.
func TestAPolicyChangeMapsItsRefusals(t *testing.T) {
	h, admin := policyHandlers()
	_, err := h.SetWorkflowPolicy(admin, change(0, nil, defaultLimits))
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.SetWorkflowPolicy(admin, change(0, nil, defaultLimits))
	status, ok := Status(err)
	if !ok || status != http.StatusConflict {
		t.Errorf("a stale version: %d, %v", status, err)
	}
	past := defaultLimits
	past.RunsPerHour = workflows.DefaultCeilings.RunsPerHour + 1
	_, err = h.SetWorkflowPolicy(admin, change(1, nil, past))
	status, ok = Status(err)
	if !ok || status != http.StatusUnprocessableEntity || !Detail(err) {
		t.Errorf("past the ceiling: %d, %v", status, err)
	}
}

// What validateWorkflow says is allowed keeps every kind apart from none
// too, with the limits that apply.
func TestTheAllowanceKeepsAbsentApartFromNone(t *testing.T) {
	every := toAllowance(workflows.Allowance{Limits: workflows.DefaultLimits})
	none := toAllowance(workflows.Allowance{StepKinds: []string{}, Limits: workflows.DefaultLimits})
	if every.StepKinds != nil || none.StepKinds == nil || len(*none.StepKinds) != 0 || every.Limits != defaultLimits {
		t.Errorf("every %+v, none %+v", every, none)
	}
	admins := toAllowance(workflows.Allowance{Creators: workflows.CreatorsAdmins, Limits: workflows.DefaultLimits})
	if admins.Creators != api.WorkflowCreatorsAdmins {
		t.Errorf("creators %q; want admins", admins.Creators)
	}
}
