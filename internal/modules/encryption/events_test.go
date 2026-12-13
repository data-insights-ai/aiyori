// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryption_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
)

// An event goes to its channel's readers or to one person, with
// identifiers only.
func TestEventsCarryIdentifiersOnly(t *testing.T) {
	channel, user := uuid.NewV7(), uuid.NewV7()
	e := encryption.Event{Type: encryption.GroupCommitted, ChannelID: channel}
	payload, err := e.Payload()
	if err != nil || e.Topic() != chat.ChannelTopic(channel) || string(payload) != `{"channelId":"`+channel.String()+`","type":"encryption.committed"}` {
		t.Errorf("%s, %s, %v", e.Topic(), payload, err)
	}
	if w := (encryption.Event{Type: encryption.DeviceWelcomed, UserID: user}); w.Topic() != chat.UserTopic(user) {
		t.Errorf("welcomed to %s", w.Topic())
	}
}
