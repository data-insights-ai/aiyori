// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

// What the engine in memory fills and is started by from outside: the data
// sets, which ask chat and the workflows as in the product, and a
// webhook's posts.

import (
	"context"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Webhook posts body to the workflow's URL, as another system does, and
// runs the jobs it enqueued.
func (e *Engine) Webhook(ctx context.Context, workflowID uuid.UUID, body string) error {
	if err := e.runs.WebhookReceived(ctx, workflowID, e.Integrations.Receive(workflowID, body)); err != nil {
		return err
	}
	return e.Work(ctx)
}

// noHeld: no legal hold keeps a row.
type noHeld struct{}

// HeldScope implements datasets.Holds.
func (noHeld) HeldScope(context.Context) (records.HeldScope, error) { return records.HeldScope{}, nil }

// fillers are the workflows as the data sets they fill ask for them.
type fillers struct{ e *Engine }

// OwnerOf implements datasets.Workflows.
func (f fillers) OwnerOf(ctx context.Context, workflowID uuid.UUID) (uuid.UUID, error) {
	w, err := f.e.Store.Workflow(ctx, workflowID)
	return w.OwnerID, err
}

// Waits implements datasets.Workflows.
func (f fillers) Waits(ctx context.Context, effectID uuid.UUID) (bool, error) {
	_, err := f.e.Store.RunAtStep(ctx, effectID)
	return err == nil, nil
}

// WriteDecided implements datasets.Workflows.
func (f fillers) WriteDecided(ctx context.Context, effectID uuid.UUID) error {
	return f.e.runs.Decided(ctx, effectID)
}

// DocumentsChannel implements datasets.Chat.
func (c *Chat) DocumentsChannel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	return c.Channel(ctx, id)
}

// Autonomy implements datasets.Chat: automation acts everywhere.
func (*Chat) Autonomy(context.Context, uuid.UUID) (identity.Autonomy, error) {
	return identity.AutonomyAct, nil
}

// InGroups implements datasets.Chat; there are no groups.
func (*Chat) InGroups(context.Context, uuid.UUID, []uuid.UUID) (bool, error) { return false, nil }

// MemberIDs implements datasets.Chat.
func (c *Chat) MemberIDs(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Collect(maps.Keys(c.members[channelID])), nil
}
