// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

func TestAnEventCarriesIdentifiersOnly(t *testing.T) {
	user, message := uuid.NewV7(), uuid.NewV7()
	e := scheduledmessages.Event{Type: scheduledmessages.ScheduledChanged, UserID: user, ScheduledMessageID: message}
	payload, err := e.Payload()
	want := `{"scheduledMessageId":"` + message.String() + `","type":"scheduled-messages.changed"}`
	if err != nil || string(payload) != want {
		t.Errorf("payload %s, %v", payload, err)
	}
	if e.Topic() != "user:"+user.String() {
		t.Errorf("topic %s", e.Topic())
	}
}
