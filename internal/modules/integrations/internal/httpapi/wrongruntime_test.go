// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// managedElsewhere manages one agent of the other runtime.
type managedElsewhere struct{ id uuid.UUID }

func (m managedElsewhere) WrongRuntime(_ context.Context, id uuid.UUID, _ identity.Runtime) error {
	if id == m.id {
		return identity.ErrWrongRuntime
	}
	return nil
}

// A hosted agent's webhook, its deliveries and its removal answer
// wrongRuntime to whoever manages it, and not found for every other id,
// as before (ADR 0040).
func TestTheWebhookOfTheOtherRuntimeAnswersWrongRuntime(t *testing.T) {
	harness := integrationstest.NewHarness(t)
	hosted := uuid.NewV7()
	h := NewHandlers(harness.Service, harness.Webhooks, harness.Commands, nil, managedElsewhere{hosted})
	ctx, _ := harness.Member()
	for id, want := range map[uuid.UUID]error{hosted: identity.ErrWrongRuntime, uuid.NewV7(): integrations.ErrNotFound} {
		hook, err := h.GetAgentWebhook(ctx, api.GetAgentWebhookRequestObject{AgentId: types.UUID(id)})
		if err == nil {
			apitest.Answer(t, hook)
		}
		if !errors.Is(err, want) {
			t.Errorf("read: %v, want %v", err, want)
		}
		deliveries, err := h.ListAgentWebhookDeliveries(ctx, api.ListAgentWebhookDeliveriesRequestObject{AgentId: types.UUID(id)})
		if err == nil {
			apitest.Answer(t, deliveries)
		}
		if !errors.Is(err, want) {
			t.Errorf("deliveries: %v, want %v", err, want)
		}
		removed, err := h.DeleteAgentWebhook(ctx, api.DeleteAgentWebhookRequestObject{AgentId: types.UUID(id)})
		if err == nil {
			apitest.Answer(t, removed)
		}
		if !errors.Is(err, want) {
			t.Errorf("delete: %v, want %v", err, want)
		}
	}
}
