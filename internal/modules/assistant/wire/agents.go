// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi"
)

// visible are the hosted agents as the invocations module's /agents asks
// them (Provides.Agents): the ones listAgents and getAgent show the
// caller, by this module's rule, and the rest through the handlers that
// answered the assistant operations before they moved there.
type visible struct {
	assistants interface {
		Assistants(ctx context.Context) ([]assistant.Assistant, error)
		Assistant(ctx context.Context, id uuid.UUID) (assistant.Assistant, error)
	}
	hosted
}

// hosted are a hosted agent's operations, as the contract has them.
type hosted interface {
	CreateHosted(ctx context.Context, name string, owner api.AgentOwner, settings api.HostedAgentSettings) (api.HostedAgent, error)
	ChangeHosted(ctx context.Context, id uuid.UUID, change api.HostedAgentChange) (api.HostedAgent, error)
	SetHostedDisabled(ctx context.Context, id uuid.UUID, disabled bool) (api.HostedAgent, error)
	HostedCapabilities(ctx context.Context, id, channel uuid.UUID) (api.HostedAgentCapabilities, error)
}

// Visible implements module.Agents.
func (v visible) Visible(ctx context.Context) ([]module.HostedAgent, error) {
	all, err := v.assistants.Assistants(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]module.HostedAgent, len(all))
	for i, a := range all {
		out[i] = hostedAgent(a)
	}
	return out, nil
}

// VisibleOne implements module.Agents.
func (v visible) VisibleOne(ctx context.Context, id uuid.UUID) (module.HostedAgent, bool, error) {
	a, err := v.assistants.Assistant(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) {
		return module.HostedAgent{}, false, nil
	}
	if err != nil {
		return module.HostedAgent{}, false, err
	}
	return hostedAgent(a), true, nil
}

func hostedAgent(a assistant.Assistant) module.HostedAgent {
	settings := httpapi.ToAssistant(a)
	h := module.HostedAgent{ID: a.ID, DisplayName: a.DisplayName, Initials: a.Initials, Disabled: a.Disabled, Settings: &settings}
	if a.OwnerID != nil {
		h.Owner = *a.OwnerID
	}
	return h
}
