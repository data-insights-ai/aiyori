// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/upkeep"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// keeping is a channel's upkeep on the answers' world with the real
// record: the api's half and the work role's.
type keeping struct {
	*remembering
	docs     *documentTools
	jobs     []upkeep.Job
	grants   *assistanttest.Grants
	document uuid.UUID
}

func (k *keeping) EnqueueUpkeep(_ context.Context, j upkeep.Job) error {
	if !slices.Contains(k.jobs, j) {
		k.jobs = append(k.jobs, j)
	}
	return nil
}

func newKeeping(t *testing.T) *keeping {
	t.Helper()
	k := &keeping{remembering: newRemembering(t), docs: &documentTools{}, grants: assistanttest.NewGrants(), document: uuid.NewV7()}
	k.now, k.modules = time.Now(), k.docs
	return k
}

func (k *keeping) starter() *upkeep.Starter {
	checker, ok := k.billing.(runs.Checker)
	if !ok {
		k.t.Fatalf("billing %T checks nothing", k.billing)
	}
	return upkeep.NewStarter(upkeep.StartPorts{
		Settings: k.store, Models: k.models, Billing: checker, Runs: k.runs, Grants: k.grants, Digests: k.summaries, Queue: k, Chat: k.chats,
		Now: func() time.Time { return k.now },
	}, k.limits)
}

func (k *keeping) keeper() *upkeep.Keeper {
	return upkeep.NewKeeper(upkeep.KeeperPorts{
		Store: k.store, Runs: k.runs, Models: k.models, Billing: k.billing, Callers: k.identities, Writer: k.writer, Chat: k.chats,
		People: k.identities, Memory: k.memories, ModuleTools: k.modules, Digests: k.summaries, Audit: k.audit,
		Now: func() time.Time { return k.now },
	}, k.limits)
}

func (k *keeping) run() module.UpkeepRun {
	return module.UpkeepRun{
		ID: uuid.NewV7(), AssistantID: k.helper.ID, ChannelID: k.general, For: k.adaID,
		Document:   func(context.Context) (uuid.UUID, error) { return k.document, nil },
		WorkflowID: uuid.NewV7(), WorkflowRunID: uuid.NewV7(), RunDepth: 1,
	}
}

// kept starts u, does its job and returns how it ended.
func (k *keeping) kept(u module.UpkeepRun) chat.Answer {
	k.t.Helper()
	state, err := k.starter().KeepUp(k.t.Context(), u)
	if err != nil || state.State != chat.AnswerWriting || len(k.jobs) == 0 {
		k.t.Fatalf("started: %+v %v, jobs %v", state, err, k.jobs)
	}
	// Asked again while it runs, it starts nothing more.
	if state, err = k.starter().KeepUp(k.t.Context(), u); err != nil || !state.Open() || len(k.jobs) != 1 {
		k.t.Fatalf("again: %+v %v, jobs %v", state, err, k.jobs)
	}
	job := k.jobs[0]
	k.jobs = nil
	if err := k.keeper().Keep(k.t.Context(), job); err != nil {
		k.t.Fatal(err)
	}
	state, err = k.starter().KeepUp(k.t.Context(), u)
	if err != nil {
		k.t.Fatal(err)
	}
	return state
}

func (k *keeping) entry(kind memory.Kind) memory.Entry {
	k.t.Helper()
	page, err := k.parts.Record.Entries(k.ada, k.general, memory.Filter{Kind: kind}, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 1 {
		k.t.Fatalf("%d entries of kind %s, %v", len(page.Items), kind, err)
	}
	return page.Items[0]
}

// An upkeep reads the channel and its record, writes entries, closes
// those that are done, edits the one document and keeps the digest; it
// posts nothing, and the channel side pays for the workflow's run.
func TestAnUpkeepKeepsTheRecordTheDocumentAndTheDigest(t *testing.T) {
	k := newKeeping(t)
	bob, _ := k.bob()
	asked := k.post(k.ada, k.general, "Who writes the notes?")
	open, err := k.memories.Propose(k.ada, memory.Proposal{ChannelID: k.general, Entries: []memory.NewEntry{
		{Kind: memory.KindQuestion, Text: "Who writes the notes?", MessageID: asked.ID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.parts.Record.Confirm(k.ada, open[0].ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	news := k.post(bob, k.general, "I do. We ship on Friday.")
	before := len(k.messagesOf(k.general))
	k.writer = &assistanttest.Writer{Pieces: []string{"Bob writes the notes; **Friday** we ship."}, Usage: k.writer.Usage, Rounds: []assistanttest.Round{
		{Pieces: []string{"Let me see."}, Calls: []runs.ToolCall{
			{ID: "p", Name: "propose_entries", Input: map[string]any{"entries": []any{
				map[string]any{"kind": "decision", "text": "We ship on Friday", "message": news.ID.String()},
			}}},
			{ID: "c", Name: "close_entries", Input: map[string]any{"entries": []any{open[0].ID.String()}}},
			{ID: "x", Name: "edit_document", Input: map[string]any{"documentId": uuid.NewV7().String()}},
			{ID: "e", Name: "edit_document", Input: map[string]any{"documentId": k.document.String()}},
		}},
	}}
	u := k.run()
	if state := k.kept(u); state.State != chat.AnswerDone || state.Problem != "" {
		t.Fatalf("ended %+v", state)
	}
	if got := k.entry(memory.KindDecision); !got.InEffect() || got.ProposedBy != k.helper.ID {
		t.Errorf("decision %+v", got)
	}
	if got := k.entry(memory.KindQuestion); !got.Closed() || got.ClosedBy != k.helper.ID {
		t.Errorf("question %+v", got)
	}
	// The other document was refused before it reached the api.
	if len(k.docs.edited) != 1 || k.docs.edited[0].RunID != u.ID {
		t.Errorf("edited %+v", k.docs.edited)
	}
	d, found, err := k.starter().ChannelDigest(k.ada, k.helper.ID, k.general)
	if err != nil || !found || d.Text != "Bob writes the notes; **Friday** we ship." {
		t.Errorf("digest %+v %v %v", d, found, err)
	}
	if n := len(k.messagesOf(k.general)); n != before {
		t.Errorf("%d messages, before %d: an upkeep posts nothing", n, before)
	}
	r, _ := k.runs.Recorded(u.ID)
	if r.Trigger != runs.TriggerWorkflow || r.BilledChannelID != k.general || r.WorkflowRunID != u.WorkflowRunID || r.Usage.CostUSD == 0 {
		t.Errorf("run %+v", r)
	}
	if g := r.ToolGrant; g == nil || g.Place != runs.PlaceUpkeep || g.WorkflowID != u.WorkflowID || g.RunDepth != 1 {
		t.Errorf("grant %+v", g)
	}
	// A message the digest was written from is gone, and the digest with it.
	if _, err := k.summaries.ForgetMessage(t.Context(), news.ID); err != nil {
		t.Fatal(err)
	}
	if _, found, err = k.starter().ChannelDigest(k.ada, k.helper.ID, k.general); err != nil || found {
		t.Errorf("digest after the message went: %v %v", found, err)
	}
}

// A message deleted or edited while the model writes takes the digest with
// it, as its event came before there was one.
func TestADigestIsNotKeptOfAMessageThatChangedMeanwhile(t *testing.T) {
	for name, change := range map[string]func(*keeping, uuid.UUID) error{
		"deleted": func(k *keeping, id uuid.UUID) error { return k.chats.Delete(k.ada, id) },
		"edited": func(k *keeping, id uuid.UUID) error {
			_, err := k.chats.Edit(k.ada, id, new("We ship on Monday."))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			k := newKeeping(t)
			m := k.post(k.ada, k.general, "We ship on Friday.")
			k.writer = &assistanttest.Writer{Pieces: []string{"Friday."}, Usage: k.writer.Usage, OnCall: func(runs.Call) error { return change(k, m.ID) }}
			k.kept(k.run())
			if n, err := k.summaries.ForgetMessage(t.Context(), m.ID); err != nil || n != 0 {
				t.Errorf("%d digests kept, %v", n, err)
			}
		})
	}
}

// A digest that a legal hold keeps after a message of it is deleted or
// edited is shown to nobody.
func TestAHeldDigestOfAChangedMessageIsNotShown(t *testing.T) {
	k := newKeeping(t)
	m := k.post(k.ada, k.general, "We ship on Friday.")
	k.kept(k.run())
	k.now = k.now.Add(time.Minute)
	if _, found, err := k.starter().ChannelDigest(k.ada, k.helper.ID, k.general); err != nil || !found {
		t.Fatalf("before: %v %v", found, err)
	}
	// No event reaches the summaries here, as the hold skips it.
	if _, err := k.chats.Edit(k.ada, m.ID, new("We ship on Monday.")); err != nil {
		t.Fatal(err)
	}
	if d, found, err := k.starter().ChannelDigest(k.ada, k.helper.ID, k.general); err != nil || found {
		t.Errorf("after the edit: %+v %v %v", d, found, err)
	}
}

// The model reads the record with the entries' ids, what is new and the
// document, and is offered nothing that posts, asks or acts later.
func TestAnUpkeepIsOfferedOnlyWhatKeeps(t *testing.T) {
	k := newKeeping(t)
	k.post(k.ada, k.general, "Hello")
	u := k.run()
	u.Since = k.now.Add(-time.Hour)
	k.kept(u)
	call := k.writer.Calls()[0]
	var offered []string
	for _, s := range call.Tools {
		offered = append(offered, s.Name)
	}
	slices.Sort(offered)
	// Nothing to close without an entry.
	if !slices.Equal(offered, []string{"edit_document", "propose_entries", "read_document"}) {
		t.Errorf("offered %v", offered)
	}
	task := call.Messages[slices.IndexFunc(call.Messages, func(m runs.Message) bool { return strings.Contains(m.Text, "newSince") })].Text
	if !strings.Contains(task, k.document.String()) || !strings.Contains(task, u.Since.UTC().Format(time.RFC3339)) {
		t.Errorf("task %s", task)
	}
}

// What the workflow no longer waits for writes nothing more, and its end
// stays.
func TestAnEndedUpkeepWritesNothing(t *testing.T) {
	k := newKeeping(t)
	m := k.post(k.ada, k.general, "We ship on Friday.")
	u := k.run()
	k.writer = &assistanttest.Writer{Pieces: []string{"Digest"}, Usage: k.writer.Usage, Rounds: []assistanttest.Round{
		{Calls: []runs.ToolCall{{ID: "p", Name: "propose_entries", Input: map[string]any{"entries": []any{
			map[string]any{"kind": "decision", "text": "We ship on Friday", "message": m.ID.String()},
		}}}}},
	}, OnCall: func(runs.Call) error {
		err := k.runs.EndRun(context.Background(), runs.Run{ID: u.ID, State: chat.AnswerFailed, Problem: chat.ProblemCanceled, FinishedAt: new(k.now)})
		return err
	}}
	if state := k.kept(u); state.Problem != chat.ProblemCanceled {
		t.Errorf("ended %+v", state)
	}
	page, err := k.parts.Record.Entries(k.ada, k.general, memory.Filter{}, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 0 {
		t.Errorf("entries %+v %v", page.Items, err)
	}
	if _, found, _ := k.starter().ChannelDigest(k.ada, k.helper.ID, k.general); found {
		t.Error("an ended run left a digest")
	}
}

// A run canceled while the model writes leaves the digest before as it is.
func TestACanceledUpkeepReplacesNoDigest(t *testing.T) {
	k := newKeeping(t)
	k.post(k.ada, k.general, "We ship on Friday.")
	usage := k.writer.Usage
	k.writer = &assistanttest.Writer{Pieces: []string{"First"}, Usage: usage}
	k.kept(k.run())
	u := k.run()
	k.writer = &assistanttest.Writer{Pieces: []string{"Second"}, Usage: usage, OnCall: func(runs.Call) error {
		return k.starter().EndUpkeep(context.Background(), u.ID)
	}}
	if err := k.grants.PutToolGrantTx(t.Context(), u.ID, runs.ToolGrant{Place: runs.PlaceUpkeep}, k.now); err != nil {
		t.Fatal(err)
	}
	if state := k.kept(u); state.Problem != chat.ProblemCanceled {
		t.Errorf("ended %+v", state)
	}
	d, found, err := k.starter().ChannelDigest(k.ada, k.helper.ID, k.general)
	if err != nil || !found || d.Text != "First" {
		t.Errorf("digest %+v %v %v", d, found, err)
	}
}

// A run nobody pays for, or whose assistant is gone, asks for no document,
// as that would create the channel's.
func TestAnUpkeepThatMayNotStartAsksForNoDocument(t *testing.T) {
	k := newKeeping(t)
	u := k.run()
	u.AssistantID = uuid.NewV7()
	u.Document = func(context.Context) (uuid.UUID, error) {
		t.Error("asked for the document")
		return uuid.UUID{}, nil
	}
	state, err := k.starter().KeepUp(t.Context(), u)
	if err != nil || state.State != chat.AnswerFailed || len(k.jobs) != 0 {
		t.Errorf("%+v %v, jobs %v", state, err, k.jobs)
	}
}

// EndUpkeep ends a run the api granted as an upkeep, and no other.
func TestOnlyAnUpkeepIsEndedAsOne(t *testing.T) {
	k := newKeeping(t)
	upkept, answer := uuid.NewV7(), uuid.NewV7()
	for id, place := range map[uuid.UUID]runs.GrantPlace{upkept: runs.PlaceUpkeep, answer: runs.PlaceMentions} {
		r := runs.Run{ID: id, AssistantID: k.helper.ID, ChannelID: k.general, State: chat.AnswerWriting, StartedAt: k.now}
		started, err := k.runs.StartRun(t.Context(), r, 10)
		if err != nil || !started {
			t.Fatalf("started %v, %v", started, err)
		}
		if err := k.grants.PutToolGrantTx(t.Context(), id, runs.ToolGrant{Place: place}, k.now); err != nil {
			t.Fatal(err)
		}
		if err := k.starter().EndUpkeep(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if r, _ := k.runs.Recorded(upkept); r.Problem != chat.ProblemCanceled {
		t.Errorf("upkeep %+v", r)
	}
	if r, _ := k.runs.Recorded(answer); r.State != chat.AnswerWriting {
		t.Errorf("answer %+v", r)
	}
	if err := k.starter().EndUpkeep(t.Context(), uuid.NewV7()); err != nil {
		t.Errorf("a run without a grant: %v", err)
	}
}

// An assistant that left the channel, or a channel that lets none answer,
// ends the run with why, and no model is asked.
func TestAnUpkeepOutsideItsChannelFails(t *testing.T) {
	k := newKeeping(t)
	k.post(k.ada, k.general, "Hello")
	if err := k.chats.RemoveMember(k.ada, k.general, k.helper.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.chats.UpdateChannel(k.ada, k.general, channels.ChannelChange{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	if state := k.kept(k.run()); state.Problem != chat.ProblemNoAccess || len(k.writer.Calls()) != 0 {
		t.Errorf("ended %+v after %d calls", state, len(k.writer.Calls()))
	}
	k.jobs = nil
	gone := k.run()
	gone.AssistantID = uuid.NewV7()
	if state, err := k.starter().KeepUp(t.Context(), gone); err != nil || state.Problem != chat.ProblemNoAccess || len(k.jobs) != 0 {
		t.Errorf("an unknown assistant: %+v %v", state, err)
	}
}

// An upkeep of an encrypted channel ends once, without access: the model
// is not called, nothing is written and there is no digest.
func TestAnUpkeepReadsNoEncryptedChannel(t *testing.T) {
	k := newKeeping(t)
	k.post(k.ada, k.general, "We ship on Friday.")
	k.chatStore.SetEncrypted(k.general)
	state := k.kept(k.run())
	if state.State != chat.AnswerFailed || state.Problem != chat.ProblemNoAccess {
		t.Errorf("ended %+v", state)
	}
	if calls := k.writer.Calls(); len(calls) != 0 || len(k.docs.edited) != 0 || len(k.jobs) != 0 {
		t.Errorf("calls %+v, edited %+v, jobs %+v", calls, k.docs.edited, k.jobs)
	}
	if d, found, err := k.starter().ChannelDigest(k.ada, k.helper.ID, k.general); err != nil || found {
		t.Errorf("digest %+v %v %v", d, found, err)
	}
}
