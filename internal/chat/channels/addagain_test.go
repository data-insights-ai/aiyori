// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Adding someone who is a member already changes nothing: no line in the
// channel, no event to its readers and no audit entry, so nobody fills a
// channel by adding one person again and again.
func TestAddingAMemberAgainChangesNothing(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	_, bobID := h.Member()
	c := h.Channel(ada, "team", chat.KindPrivate)
	first, err := h.Channels.AddMember(ada, c.ID, bobID)
	if err != nil {
		t.Fatal(err)
	}
	lines := func() int {
		page, err := h.History.Messages(ada, c.ID, uuid.UUID{}, 50)
		if err != nil {
			t.Fatal(err)
		}
		return len(page.Items)
	}
	before := lines()
	h.Store.Events()
	for range 2 {
		again, err := h.Channels.AddMember(ada, c.ID, bobID)
		if err != nil || again != first {
			t.Errorf("added again: %+v, %v; want %+v", again, err, first)
		}
	}
	if err := h.Channels.AdmitMember(ada, c.ID, bobID); err != nil {
		t.Errorf("admitted again: %v", err)
	}
	if after := lines(); after != before {
		t.Errorf("%d lines in the channel, %d before", after, before)
	}
	if events := h.Store.Events(); len(events) != 0 {
		t.Errorf("events %+v, want none", events)
	}
	added := 0
	for _, e := range h.Audit.Entries() {
		if e.Action == audit.MemberAdded && slices.Contains([]string{chat.MemberTarget(c.ID, bobID)}, e.Target) {
			added++
		}
	}
	if added != 1 {
		t.Errorf("%d audit entries of the add, want one", added)
	}
}
