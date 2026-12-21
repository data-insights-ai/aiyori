// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feeds

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// The audit log is a stored format: a feed's agent stays under the key
// assistantId that the records before 0.5.0 have.
func TestAFeedsAgentIsRecordedUnderItsStoredKey(t *testing.T) {
	rec := &audittest.Recorder{}
	s := NewService(meetings.NewService(meetings.Ports{Audit: rec}))
	agent := uuid.NewV7()
	s.recordFeed(t.Context(), audit.MeetingFeedUpdated, meetings.Feed{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), AssistantID: agent})
	got := rec.Last(t).Details
	if got["assistantId"] != agent.String() || got["agentId"] != "" {
		t.Errorf("details %v", got)
	}
}
