// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// A source deleted while it was copied takes its held copy with it,
// paused as its source was or not: no manager enables a deleted webhook
// or rule, and a person's deleted task waits in no list.
func TestADeletedSourceTakesItsPausedCopy(t *testing.T) {
	id := ids(4)
	paused := time.Now()
	for name, src := range map[string]*sources{
		"a paused webhook": func() *sources {
			s, _ := webhooks(1)
			s.hooks[0].ID, s.hooks[0].PausedAt = id[0], &paused
			return s
		}(),
		"a rule": {rules: []module.CopiedRule{{ID: id[0], ChannelID: id[1], AgentID: id[2], Kind: "message", Words: []string{"bug"}}}},
		"a task of a person who left": {gone: id[3], tasks: []module.CopiedTask{
			{ID: id[0], AgentID: id[2], UserID: id[3], Instruction: "Report", Repeat: "daily", RunAt: now},
		}},
		"a task for review": {tasks: []module.CopiedTask{
			{ID: id[0], AgentID: id[2], UserID: id[3], Instruction: "Report", Repeat: "daily", RunAt: now, Bounded: true},
		}},
	} {
		src.onMark = func() { src.hooks, src.rules, src.tasks = nil, nil, nil }
		store := &workflowstest.Store{}
		if _, err := newCopy(store, src).Copy(t.Context()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if w, err := store.Workflow(t.Context(), id[0]); !errors.Is(err, workflows.ErrNotFound) {
			t.Errorf("%s: %+v %v; want the copy gone", name, w, err)
		}
		review := slices.ContainsFunc(store.Events(), func(e workflows.Event) bool { return e.Review && e.WorkflowID == id[0] })
		if want := name == "a task for review"; review != want {
			t.Errorf("%s: Waiting for you told %v; want %v", name, review, want)
		}
	}
}

// A webhook paused and resumed by another person while it was copied
// (in the release before) is copied again as that person's, never run as
// the one before, who may have left.
func TestASourceHandedOverWhileCopiedIsTheNewOwners(t *testing.T) {
	src, hook := webhooks(1)
	other := uuid.NewV7()
	src.onMark = func() { src.hooks[0].CreatedBy = other }
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err == nil {
		t.Fatal("the copy of a source handed over reported nothing")
	}
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), hook[0])
	if err != nil || !got.Enabled || got.OwnerID != other {
		t.Errorf("%+v %v; want it running as %v", got, err, other)
	}
}

// A source that changed while it was copied and then went before the
// next round takes its held copy with it at that round.
func TestASourceChangedThenDeletedTakesItsCopy(t *testing.T) {
	id := ids(3)
	src := &sources{rules: []module.CopiedRule{{ID: id[0], ChannelID: id[1], AgentID: id[2], Kind: "message", Words: []string{"bug"}, Read: "a"}}}
	src.onMark = func() { src.rules[0].Read = "b" }
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err == nil {
		t.Fatal("the copy of a changed rule reported nothing")
	}
	if _, err := store.Workflow(t.Context(), id[0]); err != nil {
		t.Fatalf("the held copy: %v", err)
	}
	src.rules = nil
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w, err := store.Workflow(t.Context(), id[0]); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("%+v %v; want the copy gone with its rule", w, err)
	}
}

// A task that became one to review while it was copied is held for
// review at the next round, and its person is told then.
func TestATaskBoundedWhileCopiedTellsItsPerson(t *testing.T) {
	id := ids(3)
	src := &sources{tasks: []module.CopiedTask{{ID: id[0], AgentID: id[2], UserID: id[1], Instruction: "Report", Repeat: "daily", RunAt: now, Read: "a"}}}
	src.onMark = func() { src.tasks[0].Read, src.tasks[0].Bounded = "b", true }
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err == nil {
		t.Fatal("the copy of a changed task reported nothing")
	}
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), id[0])
	told := slices.ContainsFunc(store.Events(), func(e workflows.Event) bool {
		return e.Review && e.PersonID == id[1] && len(e.Notices) == 1
	})
	if err != nil || got.PausedReason != workflows.ErrorReview || !told {
		t.Errorf("%+v %v, told %v; want it held for review and its person told", got, err, told)
	}
}
