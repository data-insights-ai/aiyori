// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feeds

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// Another manager may drop the assistant or limit the feed to one
// meeting, never choose another assistant or widen its meetings.
func TestOnlyANarrowingKeepsWithinTheFeed(t *testing.T) {
	assistant := uuid.NewV7()
	f := meetings.Feed{AssistantID: assistant}
	for _, c := range []struct {
		in   meetings.FeedSettings
		want bool
	}{
		{meetings.FeedSettings{AssistantID: assistant}, true},
		{meetings.FeedSettings{}, true},
		{meetings.FeedSettings{AssistantID: assistant, MeetingID: "85746065432"}, true},
		{meetings.FeedSettings{AssistantID: uuid.NewV7()}, false},
	} {
		if got := narrows(f, c.in); got != c.want {
			t.Errorf("narrows(%+v) = %v", c.in, got)
		}
	}
	if narrows(meetings.Feed{MeetingID: "1"}, meetings.FeedSettings{}) {
		t.Error("dropping the meeting widened the feed")
	}
}
