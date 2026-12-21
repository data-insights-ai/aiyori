// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// The audit log is a stored format: a channel's agent mode stays under
// the key assistantMode that the records before 0.5.0 have.
func TestTheAgentModeIsRecordedUnderItsStoredKey(t *testing.T) {
	got := ChannelChange{Assistant: &chat.AssistantSetting{Mode: chat.AssistantMention}}.details()
	if got["fields"] != "assistantMode" || got["assistantMode"] != "mention" {
		t.Errorf("details %v", got)
	}
}
