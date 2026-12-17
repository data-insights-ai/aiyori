// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// visible are the assistants listAssistants shows the caller, as the
// invocations module's list of every agent asks them
// (invocations.Assistants), so that list decides by this module's rule.
type visible struct {
	assistants interface {
		Assistants(ctx context.Context) ([]assistant.Assistant, error)
	}
}

// offerAssistants hands the invocations module the assistants its list
// of every agent shows; that module needs this one, so it cannot ask.
func offerAssistants(core module.Core, assistants *assistant.Service) {
	if inv, ok := core.Needed[invocations.ModuleName].(*invocations.Service); ok && inv != nil {
		inv.UseAssistants(visible{assistants})
	}
}

// Visible implements invocations.Assistants.
func (v visible) Visible(ctx context.Context) ([]invocations.Hosted, error) {
	all, err := v.assistants.Assistants(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]invocations.Hosted, len(all))
	for i, a := range all {
		out[i] = invocations.Hosted{ID: a.ID, DisplayName: a.DisplayName, Initials: a.Initials, Owner: invocations.Nobody, Disabled: a.Disabled}
		if a.OwnerID != nil {
			out[i].Owner = *a.OwnerID
		}
	}
	return out, nil
}
