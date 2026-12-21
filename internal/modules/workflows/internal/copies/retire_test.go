// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies_test

import (
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/copies"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// webhooks are copied webhooks of one channel, n of them.
func webhooks(n int) (*sources, []uuid.UUID) {
	id := ids(n + 2)
	src := &sources{}
	for _, hook := range id[2:] {
		src.hooks = append(src.hooks, integrations.Integration{
			ID: hook, Kind: integrations.KindIncoming, Name: "Hook " + hook.String()[:8], ChannelID: id[0], AccountID: id[1], CreatedBy: id[1],
		})
	}
	return src, id[2:]
}

// A copy interrupted before it marked its source leaves the workflow
// held back, so only the source fires; the next round marks the source
// and lets the workflow run. Never do both fire.
func TestAnInterruptedCopyFiresOnlyTheSource(t *testing.T) {
	src, hook := webhooks(1)
	src.failMark = 1
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err == nil {
		t.Fatal("the interrupted copy reported nothing")
	}
	held, err := store.Workflow(t.Context(), hook[0])
	if err != nil || held.Enabled || held.PausedReason != workflows.ErrorCopying || len(src.copied) != 0 {
		t.Fatalf("after the interruption: %+v, copied %v, %v", held, src.copied, err)
	}
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), hook[0])
	if err != nil || !got.Enabled || got.PausedReason != "" || !slices.Contains(src.copied, hook[0]) {
		t.Errorf("after the next round: %+v, copied %v, %v", got, src.copied, err)
	}
}

// A copy interrupted after it marked its source runs from the next round.
func TestACopyHeldAfterItsMarkRunsNextRound(t *testing.T) {
	src, hook := webhooks(1)
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	w, err := store.Workflow(t.Context(), hook[0])
	if err != nil {
		t.Fatal(err)
	}
	held := w
	held.Enabled, held.PausedReason = false, workflows.ErrorCopying
	if err := store.Update(t.Context(), held, w, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	n, err := c.Copy(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("settled %d: %v", n, err)
	}
	got, err := store.Workflow(t.Context(), hook[0])
	if err != nil || !got.Enabled || len(src.retired) != 0 {
		t.Errorf("%+v, retired %v, %v", got, src.retired, err)
	}
}

// A copy deleted while it is held back, before its source was marked,
// deletes its source, so no round brings it back; one disabled so pauses
// its source.
func TestACopyRemovedWhileHeldNeverComesBack(t *testing.T) {
	src, hook := webhooks(2)
	src.failMark = 2
	base := &workflowstest.Store{}
	c := newCopy(base, src)
	if _, err := c.Copy(t.Context()); err == nil {
		t.Fatal("the interrupted copy reported nothing")
	}
	store := copies.Retiring{Store: base, Copies: c, Logger: slog.New(slog.DiscardHandler)}
	held, err := store.Workflow(t.Context(), hook[0])
	if err != nil || held.PausedReason != workflows.ErrorCopying {
		t.Fatalf("held %+v %v", held, err)
	}
	off := held
	off.PausedReason = ""
	if err := store.Update(t.Context(), off, held, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(t.Context(), hook[1], workflowstest.NoHolds, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := base.Workflow(t.Context(), hook[0])
	if err != nil || got.Enabled || src.retired[hook[0]] || !src.retired[hook[1]] {
		t.Errorf("disabled %+v (%v), retired %v", got, err, src.retired)
	}
	if _, err := base.Workflow(t.Context(), hook[1]); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("the deleted copy came back: %v", err)
	}
}

// A held copy whose owner may no longer sign in by the next round pauses
// as ownerLost instead of running.
func TestAHeldCopyOfAnOwnerGonePauses(t *testing.T) {
	src, hook := webhooks(1)
	src.failMark = 1
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err == nil {
		t.Fatal("the interrupted copy reported nothing")
	}
	src.gone = src.hooks[0].CreatedBy
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), hook[0])
	if err != nil || got.Enabled || got.PausedReason != workflows.ErrorOwnerLost {
		t.Errorf("%+v %v", got, err)
	}
}

// Disabling a copy pauses its source and deleting it deletes the source
// at once, through the store the module uses.
func TestDisablingOrDeletingACopyRetiresItsSourceAtOnce(t *testing.T) {
	src, hook, c, base := copiedWebhooks(t)
	stopBoth(t, copies.Retiring{Store: base, Copies: c, Logger: slog.New(slog.DiscardHandler)}, hook)
	checkRetired(t, src, hook)
}

// What disabled or deleted a copy past that store the round settles.
func TestTheRoundRetiresTheSourceOfACopyStoppedElsewhere(t *testing.T) {
	src, hook, c, base := copiedWebhooks(t)
	stopBoth(t, base, hook)
	n, err := c.Copy(t.Context())
	if err != nil || n != 2 {
		t.Fatalf("settled %d: %v", n, err)
	}
	checkRetired(t, src, hook)
}

func copiedWebhooks(t *testing.T) (*sources, []uuid.UUID, *copies.Service, *workflowstest.Store) {
	t.Helper()
	src, hook := webhooks(2)
	base := &workflowstest.Store{}
	c := newCopy(base, src)
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	return src, hook, c, base
}

// stopBoth disables the first copy and deletes the second.
func stopBoth(t *testing.T, store workflows.Store, hook []uuid.UUID) {
	t.Helper()
	w, err := store.Workflow(t.Context(), hook[0])
	if err != nil {
		t.Fatal(err)
	}
	off := w
	off.Enabled = false
	if err := store.Update(t.Context(), off, w, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(t.Context(), hook[1], workflowstest.NoHolds, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
}

func checkRetired(t *testing.T, src *sources, hook []uuid.UUID) {
	t.Helper()
	paused, pausedOK := src.retired[hook[0]]
	if !pausedOK || paused || !src.retired[hook[1]] {
		t.Errorf("retired %v", src.retired)
	}
}

// A source edited through its own operations while it is copied stays
// unmarked, firing itself; the next round copies it again as it is now
// and only then lets its workflow run.
func TestASourceEditedWhileCopiedIsCopiedAgain(t *testing.T) {
	src, hook := webhooks(1)
	src.hooks[0].Kind, src.hooks[0].URL = integrations.KindOutgoing, "https://old.example.org/hook"
	src.onMark = func() { src.hooks[0].URL = "https://new.example.org/hook" }
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err == nil {
		t.Fatal("the copy of an edited source reported nothing")
	}
	held, err := store.Workflow(t.Context(), hook[0])
	if err != nil || held.Enabled || slices.Contains(src.copied, hook[0]) {
		t.Fatalf("after the edit: %+v %v, copied %v; want it held and the source unmarked", held, err, src.copied)
	}
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), hook[0])
	if err != nil || !got.Enabled || !strings.Contains(string(got.Definition), "new.example.org") || !slices.Contains(src.copied, hook[0]) {
		t.Errorf("the next round: %+v %s %v; want the new URL, running", got, got.Definition, err)
	}
}

// Enabling a stopped copy again resumes its source, so a rollback after
// it keeps it working.
func TestEnablingACopyAgainResumesItsSource(t *testing.T) {
	src, hook := webhooks(1)
	base := &workflowstest.Store{}
	c := newCopy(base, src)
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	store := copies.Retiring{Store: base, Copies: c, Logger: slog.New(slog.DiscardHandler)}
	on, err := store.Workflow(t.Context(), hook[0])
	if err != nil {
		t.Fatal(err)
	}
	off := on
	off.Enabled = false
	if err := store.Update(t.Context(), off, on, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if !src.paused(hook[0]) && len(src.retired) != 1 {
		t.Fatalf("disabled: retired %v", src.retired)
	}
	enabler := uuid.NewV7()
	if err := store.Update(t.Context(), on, off, false, enabler, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(src.resumed, []uuid.UUID{hook[0], hook[0]}) || !slices.Equal(src.resumedBy, []uuid.UUID{enabler}) {
		t.Errorf("resumed %v by %v; want the webhook, by %v, and the rule source asked", src.resumed, src.resumedBy, enabler)
	}
}

// A rule edited while it is copied is marked only once copied as it is
// now, as a webhook is.
func TestARuleEditedWhileCopiedIsCopiedAgain(t *testing.T) {
	id := ids(4)
	src := &sources{rules: []module.CopiedRule{{
		ID: id[0], ChannelID: id[1], AgentID: id[2], CreatedBy: id[3], Name: "Triage", Kind: "file", Instruction: "Sum it up.", Read: "v1",
	}}}
	src.onMark = func() { src.rules[0].Instruction, src.rules[0].Read = "Sum it up in German.", "v2" }
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err == nil || slices.Contains(src.copied, id[0]) {
		t.Fatalf("an edited rule was marked: %v %v", err, src.copied)
	}
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), id[0])
	if err != nil || !got.Enabled || !strings.Contains(string(got.Definition), "German") {
		t.Errorf("the next round: %+v %s %v", got, got.Definition, err)
	}
}

// A copy a person changed while it was stopped leaves its source retired
// when they enable it again: after a rollback the source would run what
// the workflow no longer does.
func TestEnablingAChangedCopyLeavesItsSourceRetired(t *testing.T) {
	src, hook := webhooks(1)
	base := &workflowstest.Store{}
	c := newCopy(base, src)
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	store := copies.Retiring{Store: base, Copies: c, Logger: slog.New(slog.DiscardHandler)}
	on, err := store.Workflow(t.Context(), hook[0])
	if err != nil {
		t.Fatal(err)
	}
	off := on
	off.Enabled = false
	if err := store.Update(t.Context(), off, on, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	edited := off
	edited.Version, edited.CopyLimits = off.Version+1, false
	edited.Definition = []byte(`{"trigger":{"kind":"webhook"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	if err := store.Update(t.Context(), edited, off, true, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	read, err := store.Workflow(t.Context(), hook[0])
	if err != nil {
		t.Fatal(err)
	}
	again := read
	again.Enabled = true
	if err := store.Update(t.Context(), again, read, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if len(src.resumed) != 0 {
		t.Errorf("resumed %v; want the source left retired", src.resumed)
	}
}

// A source deleted while it was copied takes its held copy with it: no
// manager enables what its person deleted.
func TestASourceDeletedWhileCopiedTakesItsCopy(t *testing.T) {
	src, hook := webhooks(1)
	src.onMark = func() { src.hooks = nil }
	store := &workflowstest.Store{}
	if _, err := newCopy(store, src).Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w, err := store.Workflow(t.Context(), hook[0]); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("the copy of a deleted source: %+v %v; want it gone", w, err)
	}
}
