// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// A question may name whom it is asked, a person who reads the channel;
// a decision names nobody. The open ones of them come due for the event
// rules' follow-ups from their confirmation on.
func TestAQuestionNamesWhomItIsAskedAndComesDueOnce(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	_, bobID := h.Person()
	_, outsiderID := h.Person()
	c := h.Channel(ada, "ops", bobID)
	m := h.Post(ada, c.ID, "Bob, can you check the backups?")
	if _, err := h.Record.Propose(ada, memory.Proposal{ChannelID: c.ID, Entries: []memory.NewEntry{
		{Kind: memory.KindDecision, Text: "Backups daily", MessageID: m.ID, OwnerID: bobID},
	}}); !errors.Is(err, memory.ErrInvalidInput) {
		t.Errorf("a decision named an owner: %v", err)
	}
	q := h.Propose(ada, c.ID, memory.NewEntry{Kind: memory.KindQuestion, Text: "Check the backups", MessageID: m.ID, OwnerID: outsiderID})
	if _, err := h.Record.Confirm(ada, q.ID, memory.Change{}); !errors.Is(err, memory.ErrInvalidInput) {
		t.Errorf("a question asked of someone outside the channel was confirmed: %v", err)
	}
	q = h.Propose(ada, c.ID, memory.NewEntry{Kind: memory.KindQuestion, Text: "Check the backups", MessageID: m.ID, OwnerID: bobID})
	confirmed, err := h.Record.Confirm(ada, q.ID, memory.Change{})
	if err != nil || confirmed.OwnerID != bobID {
		t.Fatalf("confirm: %+v %v", confirmed, err)
	}
	due, err := h.Record.FollowUpsDue(t.Context(), c.ID, memory.KindQuestion, h.Now.Add(-time.Hour), h.Now.Add(time.Minute), 10)
	if err != nil || len(due) != 1 || due[0].ID != q.ID {
		t.Errorf("due questions: %+v %v", due, err)
	}
	if due, _ = h.Record.FollowUpsDue(t.Context(), c.ID, memory.KindQuestion, h.Now.Add(time.Minute), h.Now.Add(time.Hour), 10); len(due) != 0 {
		t.Errorf("a question came due twice: %+v", due)
	}
	if _, err := h.Record.FollowUpsDue(t.Context(), c.ID, memory.KindDecision, h.Now, h.Now, 10); !errors.Is(err, memory.ErrInvalidInput) {
		t.Errorf("decisions come due: %v", err)
	}

}
