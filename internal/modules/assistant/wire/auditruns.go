// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
)

// auditRuns names who asked a run (audit.Runs) from its tool grant, which
// the api writes as it queues a person's answer (answering/jobs) and the
// work login can neither write nor change (assistant.run_tool_grants;
// migrations.TestTheWorkLoginCannotNameWhoAskedARun). The runs table is
// no such record: the work role starts runs and names their asker. A run
// no person asked through the api (an observer's, an event rule's, one an
// assistant's mention started) has no grant. A woken run's grant comes
// from its task, which the work role writes unless the person set it
// through the API (PersonSet): it names no asker otherwise.
type auditRuns struct{ grants moduletools.Grants }

func (a auditRuns) RunOf(ctx context.Context, id uuid.UUID) (audit.AskedRun, error) {
	g, err := a.grants.ToolGrant(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) {
		return audit.AskedRun{}, audit.ErrNoRun
	}
	if err != nil {
		return audit.AskedRun{}, err
	}
	return audit.AskedRun{
		Asker: g.RequestedBy, Assistant: g.AssistantID, Channel: g.ChannelID, Until: g.ExpiresAt,
		Woken: g.Woken && !g.PersonSet, WokenFrom: g.WokenFrom,
	}, nil
}
