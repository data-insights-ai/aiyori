// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// An assistant closes what the conversation says is done, marked with its
// name; a person opens it again, which takes the mark. Where automation
// only proposes, or for nobody who may post there, it closes nothing.
func TestAnAssistantClosesWhatIsDoneWhereTheChannelActs(t *testing.T) {
	a := newAutonomous(t)
	e := a.propose("Write the release notes", uuid.UUID{}, false)
	closing := memory.Closing{ChannelID: a.channel.ID, For: a.adaID, Entries: []uuid.UUID{e.ID}}

	a.setAutonomy(identity.AutonomyPropose)
	_, err := a.h.Record.Close(a.bot, closing)
	if !errors.Is(err, memory.ErrForbidden) {
		t.Fatalf("where the channel proposes: %v", err)
	}
	a.setAutonomy(identity.AutonomyAct)
	forNobody := closing
	forNobody.For = uuid.UUID{}
	_, err = a.h.Record.Close(a.bot, forNobody)
	if !errors.Is(err, memory.ErrForbidden) {
		t.Fatalf("for nobody: %v", err)
	}
	_, err = a.h.Record.Close(a.ada, closing)
	if !errors.Is(err, memory.ErrForbidden) {
		t.Fatalf("a person: %v", err)
	}
	closed, err := a.h.Record.Close(a.bot, closing)
	if err != nil || len(closed) != 1 || !closed[0].Closed() || closed[0].ClosedBy != a.botID {
		t.Fatalf("%+v, %v", closed, err)
	}
	again, err := a.h.Record.Close(a.bot, closing)
	if err != nil || len(again) != 0 {
		t.Fatalf("closed twice: %+v, %v", again, err)
	}
	opened, err := a.h.Record.Update(a.ada, e.ID, memory.Change{Closed: new(false), DueAt: new(a.h.Now.Add(time.Hour))})
	if err != nil || opened.Closed() || opened.ClosedBy != (uuid.UUID{}) {
		t.Fatalf("opened again: %+v, %v", opened, err)
	}
}

// Only the channel's own open questions and action items are closed.
func TestAnAssistantClosesNoDecisionAndNoOtherChannelsEntry(t *testing.T) {
	a := newAutonomous(t)
	runID := a.h.Post(a.bot, a.channel.ID, "Noted.").ID
	decision, err := a.h.Record.Propose(a.bot, memory.Proposal{
		ChannelID: a.channel.ID, For: a.adaID, RunID: runID,
		Entries: []memory.NewEntry{{Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: a.said.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	closing := memory.Closing{ChannelID: a.channel.ID, For: a.adaID, Entries: []uuid.UUID{decision[0].ID}}
	_, err = a.h.Record.Close(a.bot, closing)
	if !errors.Is(err, memory.ErrInvalidInput) {
		t.Errorf("a decision: %v", err)
	}
	e := a.propose("Write the release notes", uuid.UUID{}, false)
	other := a.h.Channel(a.ada, "other", a.botID)
	closing = memory.Closing{ChannelID: other.ID, For: a.adaID, Entries: []uuid.UUID{e.ID}}
	_, err = a.h.Record.Close(a.bot, closing)
	if !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("another channel's: %v", err)
	}
}
