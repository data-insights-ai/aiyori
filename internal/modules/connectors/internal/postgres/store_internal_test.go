// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/outbox/outboxtest"
)

// A removed connector's change reaches its scope's audience alone, and
// its removal only the modules (identity.ServerTopic): a member outside
// the scope, who follows the directory and their own topic, learns
// nothing of it, while the assistant module still hears it.
func TestARemovalReachesTheScopesAudienceAndTheModulesAlone(t *testing.T) {
	events, written := outboxtest.Writer(nil)
	c := changes{events: events}
	owner, gone := uuid.NewV7(), uuid.NewV7()
	audience := identity.UserTopic(owner)
	ev := connectors.Event{Type: connectors.ConnectorUpdated, ID: gone, Scope: string(connectors.ScopePerson), OwnerID: owner, Topics: []string{audience}}
	if err := c.write(outboxtest.InTx(t.Context()), ev, []uuid.UUID{gone}); err != nil {
		t.Fatal(err)
	}
	var topics []string
	for _, e := range written.All() {
		topics = append(topics, e.RoutingKey+" "+e.MessageType)
	}
	want := []string{audience + " connector.updated", identity.ServerTopic + " connector.removed"}
	if !slices.Equal(topics, want) {
		t.Errorf("written %v, want %v", topics, want)
	}
	outside := identity.UserTopic(uuid.NewV7())
	for _, e := range written.All() {
		if e.RoutingKey == identity.DirectoryTopic || e.RoutingKey == outside {
			t.Errorf("%s reached %s", e.MessageType, e.RoutingKey)
		}
	}
}
