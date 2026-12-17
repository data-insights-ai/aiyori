// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// workflowRecord is a channel of Ada's with a workflow's account in it.
type workflowRecord struct {
	h       *memorytest.Harness
	ada     context.Context
	flow    context.Context
	channel uuid.UUID
	runID   uuid.UUID
}

func newWorkflowRecord(t *testing.T) workflowRecord {
	h := memorytest.NewHarness(t)
	r := workflowRecord{h: h, runID: uuid.NewV7()}
	r.ada, _ = h.Person()
	var flowID uuid.UUID
	r.flow, flowID = h.Integration()
	r.channel = h.Channel(r.ada, "general", flowID).ID
	return r
}

// propose has the workflow's run propose a decision from a message it
// posts, as its entry step does.
func (r workflowRecord) propose() memory.Entry {
	r.h.T.Helper()
	step := r.h.Post(r.flow, r.channel, "We ship on Friday")
	got, err := r.h.Record.Propose(r.flow, memory.Proposal{
		ChannelID: r.channel, WorkflowRunID: r.runID, Propose: true,
		Entries: []memory.NewEntry{{ID: uuid.NewV7(), Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: step.ID}},
	})
	if err != nil {
		r.h.T.Fatal(err)
	}
	return got[0]
}

// decidedEvents are the committed channel-entry.decided events, each
// with its topic and payload.
func (r workflowRecord) decidedEvents() []string {
	r.h.T.Helper()
	var out []string
	for _, e := range r.h.Store.Events() {
		if string(e.Type) != memory.EntryDecided {
			continue
		}
		payload, err := e.Payload()
		if err != nil {
			r.h.T.Fatal(err)
		}
		out = append(out, e.Topic()+" "+string(payload))
	}
	return out
}

func decidedPayload(e memory.Entry) string {
	return identity.ServerTopic + ` {"channelId":"` + e.ChannelID.String() + `","entryId":"` + e.ID.String() +
		`","messageId":"` + e.MessageID.String() + `","type":"channel-entry.decided"}`
}

// The decision on a workflow's proposal is an event for the modules alone,
// with its message, which the workflow engine wakes the waiting step by:
// confirming it accepts it, rejecting it or deleting its message rejects
// it. Decided reads it, and the entry of another run counts as rejected.
func TestADecisionOnAWorkflowsProposalIsAnEvent(t *testing.T) {
	r := newWorkflowRecord(t)
	accepted, rejected, gone := r.propose(), r.propose(), r.propose()
	got, err := r.h.Service.Decided(r.ada, accepted.ID, r.runID)
	if err != nil || got != memory.DecisionOpen {
		t.Fatalf("before a decision: %q, %v", got, err)
	}
	if _, err := r.h.Record.Confirm(r.ada, accepted.ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	if err := r.h.Record.Delete(r.ada, rejected.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.h.Service.ForgetMessage(r.ada, gone.MessageID); err != nil {
		t.Fatal(err)
	}
	events := r.decidedEvents()
	want := []string{decidedPayload(accepted), decidedPayload(rejected), decidedPayload(gone)}
	if len(events) != len(want) {
		t.Fatalf("events %q, want %q", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Errorf("event %d %q, want %q", i, events[i], want[i])
		}
	}
	decisions := map[uuid.UUID]memory.Decision{
		accepted.ID: memory.DecisionAccepted, rejected.ID: memory.DecisionRejected, gone.ID: memory.DecisionRejected,
	}
	for e, want := range decisions {
		got, err := r.h.Service.Decided(r.ada, e, r.runID)
		if err != nil || got != want {
			t.Errorf("decided %v: %q, %v; want %q", e, got, err, want)
		}
	}
	other, err := r.h.Service.Decided(r.ada, accepted.ID, uuid.NewV7())
	if err != nil || other != memory.DecisionRejected {
		t.Errorf("another run's entry: %q, %v; want rejected", other, err)
	}
}

// A person's proposal waits for nobody: deciding it is no such event.
func TestAPersonsProposalDecidedIsNoEvent(t *testing.T) {
	r := newWorkflowRecord(t)
	said := r.h.Post(r.ada, r.channel, "We ship on Friday")
	e := r.h.Propose(r.ada, r.channel, memory.NewEntry{Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: said.ID})
	if _, err := r.h.Record.Confirm(r.ada, e.ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	if events := r.decidedEvents(); len(events) != 0 {
		t.Errorf("events %q; want none", events)
	}
}
