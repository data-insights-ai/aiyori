// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"reflect"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// pollDecisionStored: a closed poll's decision, by "poll" and in effect,
// is read back and listed among automation's entries.
func pollDecisionStored(t *testing.T, s memory.Store) {
	poll := newEntry(uuid.NewV7(), day)
	poll.By, poll.Acting = memory.By{Kind: memory.ByPoll}, true
	insert(t, s, poll)
	got, err := s.Entry(t.Context(), poll.ID)
	if err != nil || !reflect.DeepEqual(utc(got), poll) {
		t.Errorf("read back: %+v, %v; want %+v", got, err, poll)
	}
	listed, err := s.EntriesOf(t.Context(), poll.ChannelID, memory.Filter{Automation: true}, uuid.UUID{}, 10)
	if err != nil || len(listed) != 1 || listed[0].ID != poll.ID {
		t.Errorf("automation's entries: %+v, %v; want the poll's decision", listed, err)
	}
}
