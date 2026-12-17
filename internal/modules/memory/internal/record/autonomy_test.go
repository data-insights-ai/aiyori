// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// autonomous is a channel of Ada's with her assistant in it and a
// message of hers there.
type autonomous struct {
	h        *memorytest.Harness
	ada, bot context.Context
	adaID    uuid.UUID
	botID    uuid.UUID
	channel  chat.ChannelView
	said     chat.MessageView
}

func newAutonomous(t *testing.T) autonomous {
	h := memorytest.NewHarness(t)
	a := autonomous{h: h}
	a.ada, a.adaID = h.Person()
	a.bot, a.botID = h.Assistant(uuid.UUID{})
	a.channel = h.Channel(a.ada, "general", a.botID)
	a.said = h.Post(a.ada, a.channel.ID, "We ship on Friday, the plan is at https://docs.example/plan#top")
	return a
}

// propose has the assistant propose one entry from material, with an
// owner it chose.
func (a autonomous) propose(text string, owner uuid.UUID, propose bool, material ...memory.Material) memory.Entry {
	a.h.T.Helper()
	runID := a.h.Post(a.bot, a.channel.ID, "Noted.").ID // the answer whose run proposes
	got, err := a.h.Record.Propose(a.bot, memory.Proposal{
		ChannelID: a.channel.ID, For: a.adaID, RunID: runID, Propose: propose, Material: material,
		Entries: []memory.NewEntry{{Kind: memory.KindActionItem, Text: text, MessageID: a.said.ID, OwnerID: owner}},
	})
	if err != nil {
		a.h.T.Fatalf("propose: %v", err)
	}
	if got[0].By != (memory.By{Kind: memory.ByAssistant, RunID: runID}) {
		a.h.T.Errorf("by %+v", got[0].By)
	}
	return got[0]
}

func (a autonomous) setAutonomy(to identity.Autonomy) {
	a.h.T.Helper()
	if _, err := a.h.ChatParts.UpdateChannel(a.ada, a.channel.ID, channels.ChannelChange{Autonomy: &to}); err != nil {
		a.h.T.Fatal(err)
	}
}

func (a autonomous) message(m chat.MessageView) memory.Material {
	return memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: m.ID.String()}, Text: m.Markdown}
}

// In a channel that acts, an assistant's entry counts at once, marked
// with its run and still proposed, and a run reads it as not confirmed;
// in a channel that proposes, or for a workflow that proposes, it waits
// for a person. A person's own proposal waits either way.
func TestAutomationsEntryCountsAtOnceWhereTheChannelActs(t *testing.T) {
	a := newAutonomous(t)
	acted := a.propose("Write the release notes", uuid.UUID{}, false)
	if !acted.InEffect() || acted.State != memory.StateProposed || len(acted.Foreign) != 0 {
		t.Errorf("in a channel that acts: %+v", acted)
	}
	remembered, err := a.h.Record.Remembered(a.bot, a.channel.ID)
	if err != nil || len(remembered) != 1 || remembered[0].State != memory.StateProposed {
		t.Errorf("a run reads %+v, %v", remembered, err)
	}
	if e := a.propose("Write the changelog", uuid.UUID{}, true); e.InEffect() {
		t.Errorf("a workflow that proposes: %+v", e)
	}
	a.setAutonomy(identity.AutonomyPropose)
	if e := a.propose("Tell the client", uuid.UUID{}, false); e.InEffect() {
		t.Errorf("a channel that proposes: %+v", e)
	}
	a.setAutonomy(identity.AutonomyAct)
	own := a.h.Propose(a.ada, a.channel.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "Friday", MessageID: a.said.ID})
	if own.InEffect() || own.By.Kind != memory.ByPerson {
		t.Errorf("a person's proposal: %+v", own)
	}
}

// In a channel that acts, an entry with a URL that only a tool result
// carries is a proposal naming it; the same URL in a member's message the
// run read (the host's case, a fragment and a trailing slash aside) is
// in effect.
func TestAURLFromAToolResultIsAProposal(t *testing.T) {
	a := newAutonomous(t)
	tool := memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult, Name: "web_search"}, Text: "found https://pay.example/now"}
	e := a.propose("Pay at https://pay.example/now", uuid.UUID{}, false, tool, a.message(a.said))
	if e.InEffect() || len(e.Foreign) != 1 || !slices.Equal(e.Foreign[0].From, []memory.Origin{tool.Origin}) {
		t.Errorf("a URL from a tool result: %+v", e)
	}
	e = a.propose("Read https://DOCS.example/plan/", uuid.UUID{}, false, tool, a.message(a.said))
	if !e.InEffect() {
		t.Errorf("a URL a member wrote: %+v", e.Foreign)
	}
	bots := a.h.Post(a.bot, a.channel.ID, "see https://docs.example/other")
	e = a.propose("Read https://docs.example/other", uuid.UUID{}, false, a.message(bots))
	if e.InEffect() || len(e.Foreign) != 1 || e.Foreign[0].From[0].ID != bots.ID.String() {
		t.Errorf("a URL only an assistant's message carries: %+v", e)
	}
}

// A mention taken from a file, and an owner the assistant chose whom only
// a tool result or a file names, make proposals; an owner a member named
// does not.
func TestAMentionOrAnOwnerFromAFileOrAToolIsAProposal(t *testing.T) {
	a := newAutonomous(t)
	_, bobID := a.h.Person()
	if _, err := a.h.ChatParts.AddMember(a.ada, a.channel.ID, bobID); err != nil {
		t.Fatal(err)
	}
	mention := "<@" + bobID.String() + ">"
	file := memory.Material{Origin: memory.Origin{Kind: memory.OriginFile, ID: uuid.NewV7().String(), Name: "notes.txt"}, Text: "ask " + mention}
	tool := memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult, Name: "crm_lookup"}, Text: "owner " + mention}
	if e := a.propose("Ask "+mention, uuid.UUID{}, false, file); e.InEffect() || e.Foreign[0].From[0] != file.Origin {
		t.Errorf("a mention from a file: %+v", e)
	}
	if e := a.propose("Call the client", bobID, false, tool); e.InEffect() || e.Foreign[0].Value != mention {
		t.Errorf("an owner from a tool result: %+v", e)
	}
	if e := a.propose("Call the client", bobID, false, file); e.InEffect() {
		t.Errorf("an owner from a file: %+v", e)
	}
	named := a.h.Post(a.ada, a.channel.ID, mention+" calls the client")
	if e := a.propose("Call the client", bobID, false, tool, a.message(named)); !e.InEffect() {
		t.Errorf("an owner a member named: %+v", e.Foreign)
	}
}
