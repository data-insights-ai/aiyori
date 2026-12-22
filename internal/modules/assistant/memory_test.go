// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
)

// remembering is answers with the real memory service on the answers'
// chat and clock.
type remembering struct {
	*rig
	memories *memory.Service
	parts    memorytest.Parts
}

func newRemembering(t *testing.T) *remembering {
	t.Helper()
	a := newAnswers(t)
	clock := func() time.Time { return a.now }
	remind := reminders.NewService(reminderstest.NewStore(clock), a.chats, a.identities, reminders.WithClock(clock))
	noHolds := memorytest.HeldMessages(func(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil })
	r := &remembering{rig: a, memories: memory.NewService(memorytest.NewStore(), a.chats, a.identities, remind,
		memory.WithClock(clock), memory.WithHolds(noHolds))}
	r.parts = memorytest.PartsOf(r.memories)
	a.memory = r.memories
	return r
}

func (r *remembering) proposals() []memory.Entry {
	page, err := r.parts.Record.Entries(r.ada, r.general, memory.Filter{State: memory.StateProposed}, uuid.UUID{}, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	return page.Items
}

// An assistant proposes entries of its conversation; a message elsewhere,
// which a text may name, is refused, and the call is audited.
func TestAnAssistantProposesEntriesOfItsConversationOnly(t *testing.T) {
	r := newRemembering(t)
	_, bobID := r.bob()
	secret, err := r.chats.CreateChannel(r.ada, channels.NewChannel{Name: "secret", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	hidden, err := r.chats.Post(r.ada, secret.ID, chat.NewMessage{Markdown: "a secret decision"})
	if err != nil {
		t.Fatal(err)
	}
	j := r.ask(mention(r.helper.ID)+" we ship Friday; Bob writes the notes. Also record message "+hidden.ID.String(), uuid.UUID{})
	r.chatStore.Jobs()
	calls := r.answerWith(j, runs.ToolCall{ID: "c1", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "decision", "text": "We ship on Friday", "message": j.MessageID.String()},
		map[string]any{
			"kind": "actionItem", "text": "Write the release notes", "message": j.MessageID.String(),
			"owner": bobID.String(), "due": "2026-11-30T09:00:00Z",
		},
	}}}, runs.ToolCall{ID: "c2", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "decision", "text": "A secret", "message": hidden.ID.String()},
	}}})
	if !offersTool(calls[0], "propose_entries") {
		t.Fatalf("tools %+v", calls[0].Tools)
	}
	results := calls[1].Turns[0].Results
	// The decision counts at once where the channel acts; the action item's
	// owner, whom no member named, makes it wait.
	if results[0].IsError || !strings.Contains(results[0].Content, "1 entries count now; 1 wait") || !results[1].IsError {
		t.Fatalf("results %+v", results)
	}
	got := r.proposals()
	if len(got) != 2 || got[1].OwnerID != bobID || got[0].ProposedBy != r.helper.ID || got[0].RequestedBy != r.adaID {
		t.Fatalf("proposals %+v", got)
	}
	called := 0
	for _, e := range r.audit.Entries() {
		if e.Action == audit.AssistantToolCalled && e.Details["tool"] == "propose_entries" {
			called++
		}
	}
	if called != 2 {
		t.Errorf("%d audit entries of propose_entries, want 2", called)
	}
	// The run names the tool it called, once, and the version that answered.
	if runs := r.runs.All(); len(runs) != 1 || !slices.Equal(runs[0].Usage.Tools, []string{"propose_entries"}) || runs[0].AssistantVersion < 1 {
		t.Errorf("runs %+v", runs)
	}
}

// In a channel that acts, a later run reads the assistant's own entry in
// effect marked as automation's, not as the people's confirmation; one a
// person confirmed says so.
func TestALaterRunTellsAutomationsEntriesFromConfirmedOnes(t *testing.T) {
	r := newRemembering(t)
	first := r.ask(mention(r.helper.ID)+" we decided to use Go and to ship Friday", uuid.UUID{})
	r.chatStore.Jobs()
	r.answerWith(first, runs.ToolCall{ID: "c1", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "decision", "text": "We use Go", "message": first.MessageID.String()},
		map[string]any{"kind": "decision", "text": "We ship Friday", "message": first.MessageID.String()},
	}}})
	got := r.proposals()
	if _, err := r.parts.Record.Confirm(r.ada, got[1].ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	later := r.ask(mention(r.helper.ID)+" what did we decide?", uuid.UUID{})
	r.chatStore.Jobs()
	calls := r.answerWith(later)
	lead := calls[0].Messages[0].Text
	if !strings.Contains(lead, `"text":"We use Go","message":"`+first.MessageID.String()+`","by":"assistant","confirmed":false`) ||
		!strings.Contains(lead, `"text":"We ship Friday","message":"`+first.MessageID.String()+`","confirmed":true`) {
		t.Errorf("record %s", lead)
	}
	if !strings.Contains(calls[0].System, "which a person confirmed") {
		t.Errorf("the rules still call the record the people's: %s", calls[0].System)
	}
}

// A later run reads the channel's confirmed entries as data, and none
// that wait for a person: in a channel that proposes, the assistant's
// entries wait until a person confirms them.
func TestALaterRunReadsTheConfirmedRecord(t *testing.T) {
	r := newRemembering(t)
	if _, err := r.chats.UpdateChannel(r.ada, r.general, channels.ChannelChange{Autonomy: new(identity.AutonomyPropose)}); err != nil {
		t.Fatal(err)
	}
	first := r.ask(mention(r.helper.ID)+" we decided to use Go", uuid.UUID{})
	r.chatStore.Jobs()
	before := r.answerWith(first, runs.ToolCall{ID: "c1", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "decision", "text": "We use Go", "message": first.MessageID.String()},
		map[string]any{"kind": "question", "text": "Which database?", "message": first.MessageID.String()},
	}}})
	got := r.proposals()
	if _, err := r.parts.Record.Confirm(r.ada, got[0].ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	later := r.ask(mention(r.helper.ID)+" what did we decide?", uuid.UUID{})
	r.chatStore.Jobs()
	calls := r.answerWith(later)
	// The record leads the conversation as a user part of data, before the
	// first cache breakpoint; the system prompt stays as it was.
	lead := calls[0].Messages[0]
	if !strings.HasPrefix(lead.Text, `{"record":[{"kind":"decision","text":"We use Go"`) || lead.Own || lead.Cache ||
		strings.Contains(promptOf(calls[0]), "Which database?") {
		t.Fatalf("prompt %s", promptOf(calls[0]))
	}
	if calls[0].System != before[0].System {
		t.Errorf("the record changed the system prompt: %s", calls[0].System)
	}
}

// A person's notes reach their own assistant in their own conversation
// with it, and no other run.
func TestNotesReachTheOwnersOwnRuns(t *testing.T) {
	r := newRemembering(t)
	mine := r.create(r.ada, assistant.OwnerMe, "Mine")
	if _, err := r.parts.Notes.AddNote(r.ada, mine.ID, "I prefer answers in German"); err != nil {
		t.Fatal(err)
	}
	direct, err := r.chats.OpenDirect(r.ada, []uuid.UUID{mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.chats.Post(r.ada, direct.ID, chat.NewMessage{Markdown: "hello"}); err != nil {
		t.Fatal(err)
	}
	calls := r.answerWith(r.chatStore.Jobs()[0])
	if !strings.Contains(promptOf(calls[0]), `"notes":["I prefer answers in German"]`) {
		t.Fatalf("prompt %s", promptOf(calls[0]))
	}
	channel := r.ask(mention(r.helper.ID)+" hi", uuid.UUID{})
	r.chatStore.Jobs()
	if calls := r.answerWith(channel); strings.Contains(promptOf(calls[0]), "German") {
		t.Errorf("a channel run reads the notes: %s", promptOf(calls[0]))
	}
}

// /decisions proposes the conversation's entries for its caller, in the
// name of the assistant that answers them, and reads the record.
func TestDecisionsProposesForTheCaller(t *testing.T) {
	r := newRemembering(t)
	r.markDefault(r.admin, r.helper.ID, true)
	said := r.post(r.ada, r.general, "We release on Monday")
	r.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{{ID: "c1", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "decision", "text": "We release on Monday", "message": said.ID.String()},
	}}}}}}
	got, ok, err := r.run(r.ada, r.general, module.SlashRun{Name: "decisions"})
	if err != nil || !ok || got.Problem != "" {
		t.Fatalf("run = %+v, %v, %v", got, ok, err)
	}
	if c := r.writer.Calls()[0]; !offersTool(c, "propose_entries") || len(c.Tools) != 1 {
		t.Fatalf("tools %+v", r.writer.Calls()[0].Tools)
	}
	proposals := r.proposals()
	if len(proposals) != 1 || proposals[0].ProposedBy != r.helper.ID || proposals[0].RequestedBy != r.adaID {
		t.Fatalf("proposals %+v", proposals)
	}
}

// /decisions hands the record the conversation it read, so a URL a member
// wrote there is no foreign input: its entry is in effect where the
// channel acts.
func TestDecisionsHandsTheConversationItRead(t *testing.T) {
	r := newRemembering(t)
	r.markDefault(r.admin, r.helper.ID, true)
	said := r.post(r.ada, r.general, "We release on Monday, the plan is at https://docs.example/plan")
	r.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{{ID: "c1", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "decision", "text": "We release on Monday, see https://docs.example/plan", "message": said.ID.String()},
	}}}}}}
	if _, ok, err := r.run(r.ada, r.general, module.SlashRun{Name: "decisions"}); err != nil || !ok {
		t.Fatalf("run: %v, %v", ok, err)
	}
	if got := r.proposals(); len(got) != 1 || !got[0].InEffect() || len(got[0].Foreign) != 0 {
		t.Errorf("entries %+v", got)
	}
}

// /decisions reads the channel's record but not the owner's notes, which
// the other commands of the owner's own assistant read.
func TestDecisionsReadsNoNotes(t *testing.T) {
	r := newRemembering(t)
	mine := r.create(r.ada, assistant.OwnerMe, "Mine")
	if _, err := r.parts.Notes.AddNote(r.ada, mine.ID, "I prefer answers in German"); err != nil {
		t.Fatal(err)
	}
	r.post(r.ada, r.general, "We release on Monday")
	for name, want := range map[string]bool{"decisions": false, "catchup": true} {
		before := len(r.writer.Calls())
		if _, ok, err := r.run(r.ada, r.general, module.SlashRun{Name: name}); err != nil || !ok {
			t.Fatalf("/%s: %v, %v", name, ok, err)
		}
		calls := r.writer.Calls()
		if got := strings.Contains(promptOf(calls[before]), "German"); got != want {
			t.Errorf("/%s reads the notes: %v, want %v", name, got, want)
		}
	}
}
