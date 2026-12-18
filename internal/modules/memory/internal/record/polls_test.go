// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/record"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// polling is a channel of Ada's with Bob, Cyd, an integration's account
// and an assistant in it, on the memory module alone: no assistant or
// workflows module is built.
type polling struct {
	h                    *memorytest.Harness
	ada, bob, cyd        context.Context
	hook, bot            context.Context
	adaID, hookID, botID uuid.UUID
	bobID                uuid.UUID
	channel              uuid.UUID
}

func newPolling(t *testing.T) polling {
	h := memorytest.NewHarness(t)
	p := polling{h: h}
	p.ada, p.adaID = h.Person()
	var cydID uuid.UUID
	p.bob, p.bobID = h.Person()
	p.cyd, cydID = h.Person()
	p.hook, p.hookID = h.Integration()
	p.bot, p.botID = h.Assistant(uuid.UUID{})
	p.channel = h.Channel(p.ada, "plans", p.bobID, cydID, p.hookID, p.botID).ID
	p.autonomy(identity.AutonomyAct)
	return p
}

func (p polling) autonomy(to identity.Autonomy) {
	p.h.T.Helper()
	if _, err := p.h.ChatParts.UpdateChannel(p.ada, p.channel, channels.ChannelChange{Autonomy: &to}); err != nil {
		p.h.T.Fatal(err)
	}
}

// poll posts the question as ctx, has the voters choose the options of
// their values in turn ("1" the first), closes it as Ada (the channel's
// owner) and has the record hear that it closed.
func (p polling) poll(ctx context.Context, question string, np chat.NewPoll, votes map[context.Context]string) chat.MessageView {
	p.h.T.Helper()
	m, err := p.h.ChatParts.Post(ctx, p.channel, chat.NewMessage{Markdown: question, Poll: &np})
	if err != nil {
		p.h.T.Fatalf("post the poll: %v", err)
	}
	for voter, value := range votes {
		if _, err := p.h.ChatParts.Answer(voter, m.ID, chat.Answering{
			Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{value}}},
		}); err != nil {
			p.h.T.Fatalf("vote: %v", err)
		}
	}
	if _, err := p.h.ChatParts.UpdateInteraction(p.ada, m.ID, chat.InteractionChange{Close: true}); err != nil {
		p.h.T.Fatalf("close: %v", err)
	}
	if err := p.h.Record.PollClosed(p.h.T.Context(), m.ID); err != nil {
		p.h.T.Fatalf("hear poll.closed: %v", err)
	}
	return m
}

// entries are the channel's record.
func (p polling) entries() []memory.Entry {
	p.h.T.Helper()
	page, err := p.h.Record.Entries(p.ada, p.channel, memory.Filter{}, uuid.UUID{}, 0)
	if err != nil {
		p.h.T.Fatal(err)
	}
	return page.Items
}

// decision is the one entry of the poll m.
func (p polling) decision(m chat.MessageView) memory.Entry {
	p.h.T.Helper()
	var out []memory.Entry
	for _, e := range p.entries() {
		if e.MessageID == m.ID {
			out = append(out, e)
		}
	}
	if len(out) != 1 {
		p.h.T.Fatalf("the poll's entries %+v, want one", out)
	}
	return out[0]
}

// A closed poll adds its decision to the record, linked to it, by "poll":
// the question, the option with the most votes and the counts. Heard
// again (a redelivered event), it adds nothing more.
func TestAClosedPollRecordsItsDecision(t *testing.T) {
	p := newPolling(t)
	m := p.poll(p.ada, "Where do we meet?", chat.NewPoll{Options: []string{"Vienna", "Graz", "Linz"}},
		map[context.Context]string{p.ada: "1", p.bob: "2", p.cyd: "2"})
	e := p.decision(m)
	want := "Where do we meet?\n→ Graz\nVienna 1 · Graz 2 · Linz 0"
	if e.Kind != memory.KindDecision || e.Text != want || e.By.Kind != memory.ByPoll || e.ProposedBy != p.adaID || !e.InEffect() {
		t.Errorf("decision %+v, want %q in effect by poll", e, want)
	}
	if err := p.h.Record.PollClosed(t.Context(), m.ID); err != nil {
		t.Fatal(err)
	}
	if got := p.entries(); len(got) != 1 {
		t.Errorf("heard twice: %d entries, want one", len(got))
	}
}

// A poll's decision a person removed, in effect or a proposal they
// rejected, does not come back when the event is heard again.
func TestARemovedPollDecisionStaysRemoved(t *testing.T) {
	p := newPolling(t)
	for _, autonomy := range []identity.Autonomy{identity.AutonomyAct, identity.AutonomyPropose} {
		p.autonomy(autonomy)
		m := p.poll(p.ada, "Ship on Friday?", chat.NewPoll{Options: []string{"Yes", "No"}}, map[context.Context]string{p.bob: "1"})
		if err := p.h.Record.Delete(p.ada, p.decision(m).ID); err != nil {
			t.Fatal(err)
		}
		if err := p.h.Record.PollClosed(t.Context(), m.ID); err != nil {
			t.Fatal(err)
		}
		if got := p.entries(); len(got) != 0 {
			t.Errorf("%s: heard again after its removal: %+v", autonomy, got)
		}
	}
	if events := p.h.Store.Events(); slices.ContainsFunc(events, func(e memory.Event) bool { return e.Type == memory.EntryDecided }) {
		t.Errorf("events %+v, want no channel-entry.decided for a poll", events)
	}
}

// A channel whose record holds as many proposals as it may takes no
// poll's decision: PollClosed says the record is full (ErrFull), which
// the module logs instead of trying again.
func TestAFullRecordTakesNoPollDecision(t *testing.T) {
	p := newPolling(t)
	p.autonomy(identity.AutonomyPropose)
	said := p.h.Post(p.ada, p.channel, "Notes")
	for range memory.MaxProposed / memory.MaxPerProposal {
		entries := make([]memory.NewEntry, memory.MaxPerProposal)
		for i := range entries {
			entries[i] = memory.NewEntry{Kind: memory.KindDecision, Text: "A decision", MessageID: said.ID}
		}
		if _, err := p.h.Record.Propose(p.ada, memory.Proposal{ChannelID: p.channel, Entries: entries}); err != nil {
			t.Fatal(err)
		}
	}
	m, err := p.h.ChatParts.Post(p.ada, p.channel, chat.NewMessage{Markdown: "Ship?", Poll: &chat.NewPoll{Options: []string{"Yes", "No"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.h.ChatParts.Answer(p.bob, m.ID, chat.Answering{
		Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{"1"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.h.ChatParts.UpdateInteraction(p.ada, m.ID, chat.InteractionChange{Close: true}); err != nil {
		t.Fatal(err)
	}
	err = p.h.Record.PollClosed(t.Context(), m.ID)
	if !errors.Is(err, record.ErrFull) || !errors.Is(err, memory.ErrConflict) {
		t.Errorf("a full record: %v, want ErrFull", err)
	}
}

// deletingChat is chat that deletes the poll as its outcome was read, as
// its sender may while the decision is being recorded.
type deletingChat struct {
	memory.Chat
	delete func()
}

func (c deletingChat) Outcome(ctx context.Context, id uuid.UUID) (polls.Outcome, error) {
	o, err := c.Chat.Outcome(ctx, id)
	if c.delete != nil {
		c.delete()
	}
	return o, err
}

// A poll deleted while its decision is being recorded records nothing:
// the decision's transaction finds the message gone.
func TestAPollDeletedWhileRecordedRecordsNothing(t *testing.T) {
	p := newPolling(t)
	m, err := p.h.ChatParts.Post(p.ada, p.channel, chat.NewMessage{Markdown: "Ship?", Poll: &chat.NewPoll{Options: []string{"Yes", "No"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.h.ChatParts.Answer(p.bob, m.ID, chat.Answering{
		Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{"1"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.h.ChatParts.UpdateInteraction(p.ada, m.ID, chat.InteractionChange{Close: true}); err != nil {
		t.Fatal(err)
	}
	once := false
	racing := deletingChat{Chat: p.h.ChatParts, delete: func() {
		if once {
			return
		}
		once = true
		if err := p.h.ChatParts.Delete(p.ada, m.ID); err != nil {
			t.Fatal(err)
		}
	}}
	s := memory.NewService(p.h.Store, racing, p.h.Accounts, p.h.Reminders, memory.WithClock(func() time.Time { return p.h.Now }))
	if err := memorytest.PartsOf(s).Record.PollClosed(t.Context(), m.ID); err != nil {
		t.Fatal(err)
	}
	if got := p.entries(); len(got) != 0 {
		t.Errorf("entries %+v, want none of a deleted poll", got)
	}
}

// A tie, a poll nobody voted on and one that records no decision add
// nothing.
func TestATieNoVoteOrNoDecisionAddsNothing(t *testing.T) {
	p := newPolling(t)
	options := []string{"Yes", "No"}
	p.poll(p.ada, "Retro on Friday?", chat.NewPoll{Options: options}, map[context.Context]string{p.bob: "1", p.cyd: "2"})
	p.poll(p.ada, "Retro on Monday?", chat.NewPoll{Options: options}, nil)
	off := false
	p.poll(p.ada, "Retro on Tuesday?", chat.NewPoll{Options: options, RecordsDecision: &off}, map[context.Context]string{p.bob: "1"})
	if got := p.entries(); len(got) != 0 {
		t.Errorf("entries %+v, want none", got)
	}
}

// In a channel that proposes the decision is a proposal.
func TestAPollsDecisionIsAProposalWhereTheChannelProposes(t *testing.T) {
	p := newPolling(t)
	p.autonomy(identity.AutonomyPropose)
	m := p.poll(p.ada, "Ship on Friday?", chat.NewPoll{Options: []string{"Yes", "No"}}, map[context.Context]string{p.bob: "1"})
	if e := p.decision(m); e.InEffect() || e.State != memory.StateProposed || e.By.Kind != memory.ByPoll {
		t.Errorf("decision %+v, want a proposal", e)
	}
}

// A poll's voters are people: an integration's or an assistant's vote is
// refused, so an integration that votes its own poll and closes it
// records nothing, in a channel that acts too.
func TestOnlyPeopleVoteOnAPoll(t *testing.T) {
	p := newPolling(t)
	m, err := p.h.ChatParts.Post(p.hook, p.channel, chat.NewMessage{Markdown: "Ship on Friday?", Poll: &chat.NewPoll{Options: []string{"Yes", "No"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, voter := range []context.Context{p.hook, p.bot} {
		_, err := p.h.ChatParts.Answer(voter, m.ID, chat.Answering{
			Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{"1"}}},
		})
		if !errors.Is(err, chat.ErrForbidden) {
			t.Errorf("a vote that is no person's: %v, want forbidden", err)
		}
	}
	if _, err := p.h.ChatParts.UpdateInteraction(p.hook, m.ID, chat.InteractionChange{Close: true}); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Record.PollClosed(t.Context(), m.ID); err != nil {
		t.Fatal(err)
	}
	if got := p.entries(); len(got) != 0 {
		t.Errorf("entries %+v, want none", got)
	}
}

// A URL in an option of a poll no person sent is foreign as one in its
// question is: the decision names the option, and waits for a person.
func TestAURLInAnOptionOfAPollFromNoPersonIsAProposal(t *testing.T) {
	p := newPolling(t)
	m := p.poll(p.hook, "Where is the plan?", chat.NewPoll{Options: []string{"https://pay.example/now", "In the wiki"}},
		map[context.Context]string{p.bob: "1"})
	if e := p.decision(m); e.InEffect() || len(e.Foreign) != 1 || e.Foreign[0].Value != "https://pay.example/now" {
		t.Errorf("an integration's poll with a URL in an option: %+v", e)
	}
}

// A person's poll acts only for its sender while they may post in the
// channel: closed after they left, its decision is a proposal.
func TestAPersonsPollActsOnlyWhileItsSenderMayPost(t *testing.T) {
	p := newPolling(t)
	bobs, err := p.h.ChatParts.Post(p.bob, p.channel, chat.NewMessage{Markdown: "Ship on Friday?", Poll: &chat.NewPoll{Options: []string{"Yes", "No"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.h.ChatParts.Answer(p.cyd, bobs.ID, chat.Answering{
		Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{"1"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := p.h.ChatParts.RemoveMember(p.ada, p.channel, p.bobID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.h.ChatParts.UpdateInteraction(p.ada, bobs.ID, chat.InteractionChange{Close: true}); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Record.PollClosed(t.Context(), bobs.ID); err != nil {
		t.Fatal(err)
	}
	if e := p.decision(bobs); e.InEffect() {
		t.Errorf("the poll of a person who left: %+v, want a proposal", e)
	}
}

// In a channel that acts, a poll whose sender is no person is a proposal
// when its question carries a URL or a mention, each foreign whatever a
// member wrote, and names the poll as where it came from; a person's poll
// with the URL, and an integration's without one, is in effect.
func TestAPollFromNoPersonWithAURLOrMentionIsAProposal(t *testing.T) {
	p := newPolling(t)
	p.h.Post(p.bob, p.channel, "The plan is at https://docs.example/plan")
	yes := map[context.Context]string{p.bob: "1"}
	options := chat.NewPoll{Options: []string{"Yes", "No"}}

	hooks := p.poll(p.hook, "Adopt https://docs.example/plan?", options, yes)
	e := p.decision(hooks)
	from := []memory.Origin{{Kind: memory.OriginMessage, ID: hooks.ID.String()}}
	if e.InEffect() || len(e.Foreign) != 1 || e.Foreign[0].Value != "https://docs.example/plan" || !slices.Equal(e.Foreign[0].From, from) {
		t.Errorf("an integration's poll with a URL: %+v", e)
	}

	bots := p.poll(p.bot, "Should <@"+p.adaID.String()+"> lead the retro?", options, yes)
	if e := p.decision(bots); e.InEffect() || len(e.Foreign) != 1 || e.Foreign[0].Value != "<@"+p.adaID.String()+">" {
		t.Errorf("an assistant's poll with a mention: %+v", e)
	}

	adas := p.poll(p.ada, "Adopt https://docs.example/plan?", options, yes)
	if e := p.decision(adas); !e.InEffect() || len(e.Foreign) != 0 {
		t.Errorf("a person's poll with a URL: %+v", e)
	}

	plain := p.poll(p.hook, "Ship on Friday?", options, yes)
	if e := p.decision(plain); !e.InEffect() || e.ProposedBy != p.hookID {
		t.Errorf("an integration's poll without URL or mention: %+v", e)
	}
}
