// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/outbox/outboxtest"
)

// A workflow's change reaches its channel with its ids, and the admins'
// overview with none: an admin outside a private channel learns neither
// that it has a workflow nor when it was made. A change of the channel's
// own limits is no change of the overview.
func TestAWorkflowsChangeReachesItsChannelAndTheAdminsOverview(t *testing.T) {
	events, written := outboxtest.Writer(nil)
	channel, workflow := uuid.NewV7(), uuid.NewV7()
	ctx := outboxtest.InTx(t.Context())
	if err := writeChanged(ctx, events, workflows.Event{ChannelID: channel, WorkflowID: workflow}); err != nil {
		t.Fatal(err)
	}
	if err := writeChanged(ctx, events, workflows.Event{ChannelID: channel}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range written.All() {
		got = append(got, e.RoutingKey+" "+e.MessageType)
	}
	want := []string{
		chat.ChannelTopic(channel) + " " + workflows.EventChanged,
		identity.AdminsTopic + " " + workflows.EventOverviewChanged,
		chat.ChannelTopic(channel) + " " + workflows.EventChanged,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("written %v, want %v", got, want)
	}
	overview := string(written.All()[1].Payload)
	if strings.Contains(overview, workflow.String()) || strings.Contains(overview, channel.String()) {
		t.Errorf("the overview's event names ids: %s", overview)
	}
}
