// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"context"
	"errors"
	"testing"
	"time"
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
	return r.proposeAgain(memory.Entry{ID: uuid.NewV7(), MessageID: step.ID})
}

// proposeAgain has the run propose e's id from e's message once more, as
// a job that runs again does.
func (r workflowRecord) proposeAgain(e memory.Entry) memory.Entry {
	r.h.T.Helper()
	got, err := r.h.Record.Propose(r.flow, memory.Proposal{
		ChannelID: r.channel, WorkflowRunID: r.runID, Propose: true,
		Entries: []memory.NewEntry{{ID: e.ID, Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: e.MessageID}},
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
// it. Decided reads it; asked by another run, it is a conflict.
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
	for _, e := range []uuid.UUID{accepted.ID, rejected.ID} {
		_, err := r.h.Service.Decided(r.ada, e, uuid.NewV7())
		if !errors.Is(err, memory.ErrConflict) {
			t.Errorf("another run's entry %v: %v; want a conflict", e, err)
		}
	}
}

// A rejection is its run's: another run that proposes the same id gets a
// conflict, as an id of another channel does, and nothing is stored.
func TestARejectionIsItsRunsOnly(t *testing.T) {
	r := newWorkflowRecord(t)
	e := r.propose()
	if err := r.h.Record.Delete(r.ada, e.ID); err != nil {
		t.Fatal(err)
	}
	other := r
	other.runID = uuid.NewV7()
	_, err := r.h.Record.Propose(r.flow, memory.Proposal{
		ChannelID: r.channel, WorkflowRunID: other.runID, Propose: true,
		Entries: []memory.NewEntry{{ID: e.ID, Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: e.MessageID}},
	})
	if !errors.Is(err, memory.ErrConflict) {
		t.Errorf("another run proposing a rejected id: %v; want a conflict", err)
	}
	if _, err := r.h.Store.Entry(r.ada, e.ID); err == nil {
		t.Error("the rejected proposal came back for another run")
	}
}

// A workflow's proposal a person rejected, or whose message was deleted,
// stays rejected: its run proposing it again under the same id (a job
// that runs again) gets it as rejected, and it does not come back.
func TestARejectedWorkflowProposalDoesNotComeBack(t *testing.T) {
	r := newWorkflowRecord(t)
	rejected, gone := r.propose(), r.propose()
	if err := r.h.Record.Delete(r.ada, rejected.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.h.Service.ForgetMessage(r.ada, gone.MessageID); err != nil {
		t.Fatal(err)
	}
	for _, e := range []memory.Entry{rejected, gone} {
		again := r.proposeAgain(e)
		if !again.Rejected || again.ID != e.ID || again.InEffect() {
			t.Errorf("proposed again: %+v; want it rejected", again)
		}
		if _, err := r.h.Store.Entry(r.ada, e.ID); err == nil {
			t.Errorf("the rejected proposal %v came back", e.ID)
		}
		got, err := r.h.Service.Decided(r.ada, e.ID, r.runID)
		if err != nil || got != memory.DecisionRejected {
			t.Errorf("decided %v: %q, %v; want rejected", e.ID, got, err)
		}
	}
}

// A proposal removed without anyone's decision (its channel's retention)
// is no rejection: Decided leaves it open, so a step waiting on it waits
// for its deadline.
func TestAProposalRemovedWithoutADecisionStaysOpen(t *testing.T) {
	r := newWorkflowRecord(t)
	e := r.propose()
	r.h.Now = r.h.Now.Add(time.Hour)
	if _, err := r.h.Service.Expire(r.ada, memory.Expiry{Before: r.h.Now, Channel: r.channel}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.h.Store.Entry(r.ada, e.ID); err == nil {
		t.Fatal("the proposal did not expire")
	}
	got, err := r.h.Service.Decided(r.ada, e.ID, r.runID)
	if err != nil || got != memory.DecisionOpen {
		t.Errorf("decided: %q, %v; want open", got, err)
	}
	if events := r.decidedEvents(); len(events) != 0 {
		t.Errorf("events %q; want none", events)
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
