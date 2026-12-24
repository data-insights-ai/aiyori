// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package triggers

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A record trigger listens in the channel it names, else in its
// workflow's own, and no other kind is read as one.
func TestARecordTriggerListensWhereItSays(t *testing.T) {
	own, other := uuid.NewV7(), uuid.NewV7()
	w := workflows.Workflow{ChannelID: own, Definition: []byte(`{"trigger": {"kind": "recordChanged", "change": "overdue", "overdueMinutes": 30},
		"steps": [{"id": "say", "kind": "post", "text": "Hi"}]}`)}
	got, ok := recordTrigger(w)
	if !ok || got.place != own || got.change != changeOverdue || got.overdueMinutes != 30 {
		t.Errorf("read %+v, %v", got, ok)
	}
	w.Definition = []byte(`{"trigger": {"kind": "recordChanged", "change": "done", "place": "` + other.String() + `"},
		"steps": [{"id": "say", "kind": "post", "text": "Hi"}]}`)
	got, ok = recordTrigger(w)
	if !ok || got.place != other {
		t.Errorf("read %+v, %v", got, ok)
	}
	w.Definition = []byte(`{"trigger": {"kind": "message"}, "steps": [{"id": "say", "kind": "post", "text": "Hi"}]}`)
	got, ok = recordTrigger(w)
	if ok {
		t.Errorf("a message trigger read as %+v", got)
	}
}
