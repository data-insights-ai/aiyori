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

// The stricter of the channel's and the workflow's setting applies: only
// both acting puts a workflow's entry in effect.
func TestEachCombinationOfChannelAndWorkflow(t *testing.T) {
	a := newAutonomous(t)
	for _, tc := range []struct {
		channel  identity.Autonomy
		propose  bool
		inEffect bool
	}{
		{identity.AutonomyAct, false, true},
		{identity.AutonomyAct, true, false},
		{identity.AutonomyPropose, false, false},
		{identity.AutonomyPropose, true, false},
	} {
		a.setAutonomy(tc.channel)
		e := a.propose("Ship on Friday", uuid.UUID{}, tc.propose)
		if e.InEffect() != tc.inEffect {
			t.Errorf("channel %s, workflow proposes %v: %+v", tc.channel, tc.propose, e)
		}
	}
}

// Automation acts only for a person who may post in the channel now: the
// same entry for a person who left the channel, or for nobody (an
// observer's), is a proposal.
func TestAutomationActsOnlyForAPersonWhoMayPost(t *testing.T) {
	a := newAutonomous(t)
	_, bobID := a.h.Person()
	if _, err := a.h.ChatParts.AddMember(a.ada, a.channel.ID, bobID); err != nil {
		t.Fatal(err)
	}
	propose := func(forID uuid.UUID) memory.Entry {
		t.Helper()
		got, err := a.h.Record.Propose(a.bot, memory.Proposal{ChannelID: a.channel.ID, For: forID, Entries: []memory.NewEntry{
			{Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: a.said.ID},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return got[0]
	}
	if e := propose(bobID); !e.InEffect() {
		t.Errorf("for a member: %+v", e)
	}
	if err := a.h.ChatParts.RemoveMember(a.ada, a.channel.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if e := propose(bobID); e.InEffect() {
		t.Errorf("for a person who left: %+v", e)
	}
	if e := propose(uuid.UUID{}); e.InEffect() {
		t.Errorf("for nobody: %+v", e)
	}
}

// In a channel that acts, an entry with a URL that only a tool result
// carries is a proposal naming it; the same URL in a member's message the
// run read (the host's case, a fragment and a trailing slash aside) is
// in effect.
func TestAURLFromAToolResultIsAProposal(t *testing.T) {
	a := newAutonomous(t)
	tool := memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult}, Text: "found https://pay.example/now"}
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

// An entry names its foreign input only as far as the channel's readers
// may see it: a message of another channel, a file, a tool's result, a
// trigger's value and a step's text by their kind alone, each kind once;
// a message of the channel by its id.
func TestForeignInputNamesNothingTheChannelDoesNotShow(t *testing.T) {
	a := newAutonomous(t)
	private := a.h.Channel(a.ada, "private", a.botID)
	elsewhere := a.h.Post(a.bot, private.ID, "Pay at https://pay.example/now")
	here := a.h.Post(a.bot, a.channel.ID, "Pay at https://pay.example/now")
	carrying := func(o memory.Origin) memory.Material {
		return memory.Material{Origin: o, Text: "Pay at https://pay.example/now"}
	}
	e := a.propose("Pay at https://pay.example/now", uuid.UUID{}, false,
		a.message(elsewhere),
		carrying(memory.Origin{Kind: memory.OriginFile, ID: uuid.NewV7().String()}),
		carrying(memory.Origin{Kind: memory.OriginToolResult}),
		carrying(memory.Origin{Kind: memory.OriginToolResult}),
		carrying(memory.Origin{Kind: memory.OriginTrigger}),
		carrying(memory.Origin{Kind: memory.OriginInstruction, ID: "step"}),
		a.message(here),
	)
	want := []memory.Origin{
		{Kind: memory.OriginMessage}, {Kind: memory.OriginFile}, {Kind: memory.OriginToolResult},
		{Kind: memory.OriginTrigger}, {Kind: memory.OriginInstruction},
		{Kind: memory.OriginMessage, ID: here.ID.String()},
	}
	if len(e.Foreign) != 1 || !slices.Equal(e.Foreign[0].From, want) {
		t.Errorf("foreign input %+v, want from %+v", e.Foreign, want)
	}
}

// A workflow's entry step in a channel that acts, whose run a member's
// message started and whose assistant step read a message an incoming
// webhook's account posted, writes the assistant's answer: with that
// message's URL it is a proposal naming the webhook's message, without it
// it is in effect, marked with the workflow run. The material is what the
// entry step hands the record (runs.runMaterial).
func TestAWorkflowsEntryWithAWebhooksURLIsAProposal(t *testing.T) {
	a := newAutonomous(t)
	hook, hookID := a.h.Integration()
	flow, flowID := a.h.Integration()
	for _, id := range []uuid.UUID{hookID, flowID} {
		if _, err := a.h.ChatParts.AddMember(a.ada, a.channel.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	webhook := a.h.Post(hook, a.channel.ID, "Invoice due: https://pay.example/now")
	trigger := a.h.Post(a.ada, a.channel.ID, "/summarize")
	answer := a.h.Post(a.bot, a.channel.ID, "Pay the invoice at https://pay.example/now")
	runID := uuid.NewV7()
	write := func(text string) memory.Entry {
		t.Helper()
		step := a.h.Post(flow, a.channel.ID, text)
		got, err := a.h.Record.Propose(flow, memory.Proposal{
			ChannelID: a.channel.ID, For: a.adaID, WorkflowRunID: runID, Material: []memory.Material{
				{Origin: memory.Origin{Kind: memory.OriginInstruction, ID: "e"}, Text: "Pay ", Author: a.adaID},
				a.message(trigger), a.message(answer), a.message(webhook), a.message(a.said),
			},
			Entries: []memory.NewEntry{{Kind: memory.KindActionItem, Text: text, MessageID: step.ID, OwnerByPerson: true}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return got[0]
	}
	e := write("Pay the invoice at https://pay.example/now")
	from := memory.Origin{Kind: memory.OriginMessage, ID: webhook.ID.String()}
	if e.InEffect() || len(e.Foreign) != 1 || !slices.Contains(e.Foreign[0].From, from) {
		t.Errorf("with the webhook's URL: %+v", e)
	}
	e = write("Pay the invoice")
	if !e.InEffect() || e.By != (memory.By{Kind: memory.ByWorkflow, RunID: runID}) {
		t.Errorf("without it: %+v", e)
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
	file := memory.Material{Origin: memory.Origin{Kind: memory.OriginFile}, Text: "ask " + mention}
	tool := memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult}, Text: "owner " + mention}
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
