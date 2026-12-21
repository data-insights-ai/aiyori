// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// fakeEntries is a channel's record as the trigger reads it: an entry for
// whoever reads its channel, the overdue ones for nobody in particular.
type fakeEntries struct {
	chat    *fakeChat
	entries []memory.Entry
}

func (f *fakeEntries) Entry(ctx context.Context, id uuid.UUID) (memory.Entry, error) {
	for _, e := range f.entries {
		if e.ID != id {
			continue
		}
		if _, err := f.chat.Channel(ctx, e.ChannelID); err != nil {
			return memory.Entry{}, memory.ErrNotFound
		}
		return e, nil
	}
	return memory.Entry{}, memory.ErrNotFound
}

func (f *fakeEntries) FollowUpsDue(
	_ context.Context, channelID uuid.UUID, kind memory.Kind, from, to time.Time, after uuid.UUID, limit int,
) ([]memory.Entry, error) {
	var out []memory.Entry
	for _, e := range f.entries {
		at := e.DueAt
		if kind == memory.KindQuestion {
			at = e.ConfirmedAt
		}
		if e.ChannelID == channelID && e.Kind == kind && e.InEffect() && !e.Closed() && e.OwnerID != (uuid.UUID{}) &&
			!at.Before(from) && at.Before(to) && e.ID.Compare(after) > 0 {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b memory.Entry) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
}

// withEntries gives the world's runs a record with the entries.
func (w *world) withEntries(entries ...memory.Entry) *fakeEntries {
	f := &fakeEntries{chat: w.chat, entries: entries}
	w.runs = runs.NewService(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Labels: w.labels, Accounts: w.accounts, Audit: w.audit,
		Reminders: w.reminders, Record: w.record, Entries: f, Now: func() time.Time { return w.now },
	})
	return f
}

// entry is an open entry in effect of the channel, for the member.
func (w *world) entry(kind memory.Kind) memory.Entry {
	e := memory.Entry{
		ID: uuid.NewV7(), ChannelID: w.channel, Kind: kind, State: memory.StateConfirmed, Text: "Send the offer",
		MessageID: uuid.NewV7(), OwnerID: w.member, ConfirmedAt: w.now, CreatedAt: w.now, UpdatedAt: w.now,
	}
	if kind == memory.KindActionItem {
		e.DueAt = w.now
	}
	return e
}

// The overdue change does what an event rule of kind question or
// actionItem did: once an open entry is overdueMinutes past its time, the
// person it names is reminded of its text, once per entry and due time.
func TestAnOverdueEntryRemindsItsOwnerOnce(t *testing.T) {
	for _, kind := range []memory.Kind{memory.KindQuestion, memory.KindActionItem} {
		t.Run(string(kind), func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(`{"trigger":{"kind":"recordChanged","change":"overdue","entryKind":"` + string(kind) + `","overdueMinutes":60},` +
				`"steps":[{"id":"r","kind":"remind","personId":"{{trigger.owner}}","text":"{{trigger.text}}"}]}`)
			e := w.entry(kind)
			done := w.entry(kind)
			done.ClosedAt = w.now
			w.withEntries(e, done)
			for _, after := range []time.Duration{30 * time.Minute, 31 * time.Minute, time.Minute} {
				w.now = w.now.Add(after)
				err := w.runs.Round(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				w.work()
			}
			list, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
			if err != nil || len(list) != 1 || list[0].Data["trigger.entry"] != e.ID.String() {
				t.Fatalf("runs %+v %v", list, err)
			}
			got := w.reminders.all()
			if len(got) != 1 || got[0].UserID != w.member || got[0].Text != e.Text {
				t.Errorf("reminders %+v", got)
			}
		})
	}
}

// An entry's change starts the workflows that fire on it, once per
// change, as the entry is now: a done item reopened before it was heard
// starts nothing, and another change starts nothing.
func TestAnEntrysChangeStartsARunOnce(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"recordChanged","change":"done","entryKind":"actionItem"},` +
		`"steps":[{"id":"p","kind":"post","thread":"none","text":"Done: {{trigger.text}}"}]}`)
	e := w.entry(memory.KindActionItem)
	e.ClosedAt = w.now
	reopened := w.entry(memory.KindActionItem)
	question := w.entry(memory.KindQuestion)
	question.ClosedAt = w.now
	w.withEntries(e, reopened, question)
	for _, heard := range []struct {
		id     uuid.UUID
		change string
	}{{e.ID, "done"}, {e.ID, "done"}, {e.ID, "written"}, {reopened.ID, "done"}, {question.ID, "done"}} {
		err := w.runs.EntryChanged(context.Background(), w.channel, heard.id, heard.change)
		if err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	list, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 1 || list[0].Data["trigger.entry"] != e.ID.String() || list[0].Data["trigger.owner"] != w.member.String() {
		t.Fatalf("runs %+v %v", list, err)
	}
	if !slices.ContainsFunc(w.chat.posted(), func(p post) bool { return p.text == "Done: Send the offer" }) {
		t.Errorf("posted %v", w.chat.posted())
	}
}

// An entry a workflow's run wrote fires one level deeper than that run,
// so past the depth limit it starts nothing.
func TestAnEntryOfARunFiresDeeper(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"recordChanged","change":"written"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	pol, err := w.defs.Effective(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	writer, _, err := w.store.InsertRun(context.Background(), workflows.Run{
		ID: uuid.NewV7(), WorkflowID: wf.ID, Version: 1, ChannelID: w.channel, Trigger: "command", TriggerKey: "command:x",
		Depth: pol.Limits.RunDepth, Position: "/steps/0", Deadline: w.now.Add(time.Hour), CreatedAt: w.now, UpdatedAt: w.now,
	}, pol.Limits.Runs())
	if err != nil {
		t.Fatal(err)
	}
	deep := w.entry(memory.KindDecision)
	deep.By = memory.By{Kind: memory.ByWorkflow, RunID: writer.ID}
	person := w.entry(memory.KindDecision)
	w.withEntries(deep, person)
	for _, id := range []uuid.UUID{deep.ID, person.ID} {
		err := w.runs.EntryChanged(context.Background(), w.channel, id, "written")
		if err != nil {
			t.Fatal(err)
		}
	}
	list, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 2 || list[0].Data["trigger.entry"] != person.ID.String() || list[0].Depth != 0 {
		t.Errorf("runs %+v %v", list, err)
	}
}

// A run keeps the entry's id, never its text (docs/explanation/workflows.md, "Messages are
// read, not copied"): a step reads the text as it is when it acts, an
// edited one new, a removed one as none.
func TestARunReadsTheEntrysTextWhenItActs(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"recordChanged","change":"written"},` +
		`"steps":[{"id":"p","kind":"post","thread":"none","text":"New: {{trigger.text}}"}]}`)
	edited := w.entry(memory.KindDecision)
	removed := w.entry(memory.KindDecision)
	removed.Text = "Drop the offer"
	f := w.withEntries(edited, removed)
	for _, id := range []uuid.UUID{edited.ID, removed.ID} {
		err := w.runs.EntryChanged(context.Background(), w.channel, id, "written")
		if err != nil {
			t.Fatal(err)
		}
	}
	list, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("runs %+v %v", list, err)
	}
	for _, r := range list {
		for key, v := range r.Data {
			if strings.Contains(v, "offer") {
				t.Errorf("the run keeps the entry's text in %s: %q", key, v)
			}
		}
	}
	f.entries = []memory.Entry{edited}
	f.entries[0].Text = "Send the new offer"
	w.work()
	var texts []string
	for _, p := range w.chat.posted() {
		texts = append(texts, p.text)
	}
	slices.Sort(texts)
	if !slices.Equal(texts, []string{"New: ", "New: Send the new offer"}) {
		t.Errorf("posted %q", texts)
	}
}

// overdueFlow reminds the owner of an action item an hour past its date.
const overdueFlow = `{"trigger":{"kind":"recordChanged","change":"overdue","entryKind":"actionItem","overdueMinutes":60},` +
	`"steps":[{"id":"r","kind":"remind","personId":"{{trigger.owner}}","text":"{{trigger.text}}"}]}`

// startedFor reports which entries a workflow's runs started for, skipped
// ones among them.
func (w *world) startedFor(wf workflows.Workflow) map[string]bool {
	w.t.Helper()
	out := map[string]bool{}
	var before uuid.UUID
	for {
		list, err := w.store.Runs(context.Background(), wf.ID, uuid.UUID{}, before, 100)
		if err != nil {
			w.t.Fatal(err)
		}
		for _, r := range list {
			out[r.Data["trigger.entry"]] = true
		}
		if len(list) < 100 {
			return out
		}
		before = list[len(list)-1].ID
	}
}

// More overdue entries than one read returns all start runs, though the
// first ones stay overdue; an entry overdue before the workflow was
// enabled starts none, as a schedule's missed time does not.
func TestEveryOverdueEntryFiresOnceTheWorkflowIsOn(t *testing.T) {
	w := newWorld(t)
	before := w.entry(memory.KindActionItem)
	before.DueAt = w.now.Add(-2 * time.Hour)
	entries := []memory.Entry{before}
	for range 150 {
		entries = append(entries, w.entry(memory.KindActionItem))
	}
	wf := w.create(overdueFlow)
	w.withEntries(entries...)
	w.now = w.now.Add(61 * time.Minute)
	err := w.runs.Round(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	started := w.startedFor(wf)
	if len(started) != 150 || started[before.ID.String()] || !started[entries[150].ID.String()] {
		t.Errorf("started for %d entries, the one overdue before: %v", len(started), started[before.ID.String()])
	}
}

// An entry an assistant wrote while it answered a workflow's agent step
// fires one level deeper than that run, so past the depth limit nothing.
func TestAnAssistantsEntryForARunFiresDeeper(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"recordChanged","change":"written"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	pol, err := w.defs.Effective(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	writer, _, err := w.store.InsertRun(context.Background(), workflows.Run{
		ID: uuid.NewV7(), WorkflowID: wf.ID, Version: 1, ChannelID: w.channel, Trigger: "command", TriggerKey: "command:y",
		Depth: pol.Limits.RunDepth, Position: "/steps/0", Deadline: w.now.Add(time.Hour), CreatedAt: w.now, UpdatedAt: w.now,
	}, pol.Limits.Runs())
	if err != nil {
		t.Fatal(err)
	}
	answer := uuid.NewV7()
	w.chat.messages[answer] = chat.MessageView{
		ID: answer, ChannelID: w.channel, AuthorID: w.bot, Answer: chat.Answer{WorkflowRun: writer.ID},
	}
	e := w.entry(memory.KindDecision)
	e.By = memory.By{Kind: memory.ByAssistant, RunID: answer}
	w.withEntries(e)
	err = w.runs.EntryChanged(context.Background(), w.channel, e.ID, "written")
	if err != nil {
		t.Fatal(err)
	}
	if started := w.startedFor(wf); started[e.ID.String()] {
		t.Error("an entry past the depth limit started a run")
	}
}

// A workspace workflow hears an entry's change in each labeled channel,
// as its own account reads it there.
func TestAWorkspaceWorkflowHearsAnEntryInItsChannel(t *testing.T) {
	w := newWorld(t)
	wf := w.workspace(`{"trigger":{"kind":"recordChanged","change":"done"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	e := w.entry(memory.KindActionItem)
	e.ClosedAt = w.now
	w.withEntries(e)
	err := w.runs.EntryChanged(context.Background(), w.channel, e.ID, "done")
	if err != nil {
		t.Fatal(err)
	}
	runs := w.inChannel(wf, w.channel)
	if len(runs) != 1 || !strings.HasPrefix(runs[0].TriggerKey, "entry:"+e.ID.String()+":done:") {
		t.Errorf("runs %+v", runs)
	}
}

// A new version whose trigger becomes overdue, or a workspace workflow
// resumed in one channel, counts from then: what fell due before fires
// nothing, as when the workflow is turned on.
func TestOverdueCountsFromTheVersionAndTheResume(t *testing.T) {
	t.Run("new version", func(t *testing.T) {
		w := newWorld(t)
		wf := w.create(`{"trigger":{"kind":"recordChanged","change":"done"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
		w.now = w.now.Add(4 * time.Hour)
		old := w.entry(memory.KindActionItem)
		old.DueAt = w.now.Add(-3 * time.Hour)
		w.withEntries(old)
		_, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: wf.Version, Definition: []byte(overdueFlow)})
		if err != nil {
			t.Fatal(err)
		}
		w.now = w.now.Add(time.Minute)
		err = w.runs.Round(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if started := w.startedFor(wf); len(started) != 0 {
			t.Errorf("started for entries overdue before the version: %v", started)
		}
	})
	t.Run("resumed in a channel", func(t *testing.T) {
		w := newWorld(t)
		wf := w.workspace(overdueFlow)
		_, err := w.store.PauseIn(context.Background(), wf.ID, w.channel, "test", w.now, workflows.Event{})
		if err != nil {
			t.Fatal(err)
		}
		w.now = w.now.Add(3 * time.Hour)
		old := w.entry(memory.KindActionItem)
		old.DueAt = w.now.Add(-2 * time.Hour)
		w.withEntries(old)
		_, err = w.store.ResumeIn(context.Background(), wf.ID, w.channel, w.now, workflows.Event{})
		if err != nil {
			t.Fatal(err)
		}
		w.now = w.now.Add(time.Minute)
		err = w.runs.Round(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if runs := w.inChannel(wf, w.channel); len(runs) != 0 {
			t.Errorf("%d runs for an entry overdue while paused", len(runs))
		}
	})
}
