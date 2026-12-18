// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// visible are the assistants listAssistants and getAssistant show the
// caller, as the invocations module's list of every agent asks them
// (Provides.Agents), so that list decides by this module's rule.
type visible struct {
	assistants interface {
		Assistants(ctx context.Context) ([]assistant.Assistant, error)
		Assistant(ctx context.Context, id uuid.UUID) (assistant.Assistant, error)
	}
}

// Visible implements module.Agents.
func (v visible) Visible(ctx context.Context) ([]module.HostedAgent, error) {
	all, err := v.assistants.Assistants(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]module.HostedAgent, len(all))
	for i, a := range all {
		out[i] = hosted(a)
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
	return hosted(a), true, nil
}

func hosted(a assistant.Assistant) module.HostedAgent {
	h := module.HostedAgent{ID: a.ID, DisplayName: a.DisplayName, Initials: a.Initials, Disabled: a.Disabled}
	if a.OwnerID != nil {
		h.Owner = *a.OwnerID
	}
	return h
}
