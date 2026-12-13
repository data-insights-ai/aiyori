// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package members

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A membership change the work role states is no change the api made: a
// hold keeps none from it.
func TestAHandedOverEntryIsNoMembershipChange(t *testing.T) {
	channel, member := uuid.NewV7(), uuid.NewV7()
	e := audit.Event{Action: audit.MemberAdded, Target: chat.ChannelTarget(channel) + "/members/" + member.String(),
		Details: map[string]string{audit.HandedBy: "work"}}
	if c, ok := changeOf(channel, e); ok {
		t.Errorf("kept %+v", c)
	}
}
