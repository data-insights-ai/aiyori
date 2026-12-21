// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies_test

import (
	"context"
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

// webhooks are incoming webhooks of one channel, n of them.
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

// copied copies src into a new store and returns the copy and the store
// a module uses, on which each change sets the source at once.
func copied(t *testing.T, src *sources) (*copies.Service, *workflowstest.Store, copies.Retiring) {
	t.Helper()
	base := &workflowstest.Store{}
	c := newCopy(base, src)
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c, base, copies.Retiring{Store: base, Copies: c, Logger: slog.New(slog.DiscardHandler)}
}

// change writes f's change of workflow id through store.
func change(t *testing.T, store workflows.Store, id uuid.UUID, newVersion bool, f func(*workflows.Workflow)) {
	t.Helper()
	read, err := store.Workflow(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	next := read
	f(&next)
	if newVersion {
		next.Version, next.Definition = read.Version+1, []byte(`{"trigger":{"kind":"webhook"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	}
	if err := store.Update(t.Context(), next, read, newVersion, next.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
}

func round(t *testing.T, c *copies.Service) {
	t.Helper()
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A copy interrupted before it marked its source leaves nothing, so only
// the source fires; the next round copies it.
func TestAnInterruptedCopyLeavesNothing(t *testing.T) {
	src, hook := webhooks(1)
	src.failMark = 1
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err == nil {
		t.Fatal("the interrupted copy reported nothing")
	}
	w, err := store.Workflow(t.Context(), hook[0])
	if !errors.Is(err, workflows.ErrNotFound) || src.state(hook[0]) != module.CopySourceUncopied {
		t.Fatalf("after the interruption: %+v %v, source %q", w, err, src.state(hook[0]))
	}
	round(t, c)
	got, err := store.Workflow(t.Context(), hook[0])
	if err != nil || !got.Enabled || src.state(hook[0]) != module.CopySourceActive {
		t.Errorf("after the next round: %+v %v, source %q", got, err, src.state(hook[0]))
	}
}

// Disabling a copy pauses its source and deleting it deletes the source
// at once; enabling it again resumes the source as the person who owns
// the workflow.
func TestEachChangeOfACopySetsItsSourceAtOnce(t *testing.T) {
	src, hook := webhooks(2)
	_, _, store := copied(t, src)
	change(t, store, hook[0], false, func(w *workflows.Workflow) { w.Enabled = false })
	if err := store.Delete(t.Context(), hook[1], workflowstest.NoHolds, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if src.state(hook[0]) != module.CopySourcePaused || src.state(hook[1]) != module.CopySourceGone {
		t.Fatalf("sources %q %q", src.state(hook[0]), src.state(hook[1]))
	}
	owner := uuid.NewV7()
	change(t, store, hook[0], false, func(w *workflows.Workflow) { w.Enabled, w.OwnerID = true, owner })
	last := src.sets[len(src.sets)-1]
	if src.state(hook[0]) != module.CopySourceActive || last.by != owner {
		t.Errorf("enabled again: %q, %+v; want it active as %v", src.state(hook[0]), last, owner)
	}
}

// What changed a copy past that store the round settles.
func TestTheRoundSetsTheSourceOfACopyChangedElsewhere(t *testing.T) {
	src, hook := webhooks(2)
	c, base, _ := copied(t, src)
	change(t, base, hook[0], false, func(w *workflows.Workflow) { w.Enabled = false })
	if err := base.Delete(t.Context(), hook[1], workflowstest.NoHolds, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	n, err := c.Copy(t.Context())
	if err != nil || n != 2 || src.state(hook[0]) != module.CopySourcePaused || src.state(hook[1]) != module.CopySourceGone {
		t.Errorf("set %d: %v, sources %q %q", n, err, src.state(hook[0]), src.state(hook[1]))
	}
}

// A version written to an enabled copy pauses its source, so
// after a rollback the release before fires nothing the workflow no
// longer does (an old call URL); enabling it again leaves it paused.
func TestAVersionWrittenToARunningCopyPausesItsSource(t *testing.T) {
	src, hook := webhooks(1)
	_, _, store := copied(t, src)
	change(t, store, hook[0], true, func(*workflows.Workflow) {})
	got, err := store.Workflow(t.Context(), hook[0])
	if err != nil || !got.Enabled || src.state(hook[0]) != module.CopySourcePaused {
		t.Fatalf("the changed copy %+v %v, source %q; want it running, its source paused", got, err, src.state(hook[0]))
	}
	change(t, store, hook[0], false, func(w *workflows.Workflow) { w.Enabled = false })
	change(t, store, hook[0], false, func(w *workflows.Workflow) { w.Enabled = true })
	if src.state(hook[0]) != module.CopySourcePaused {
		t.Errorf("enabled again: %q; want it paused", src.state(hook[0]))
	}
}

// Deleting a copy whose source cannot be deleted fails. One
// deleted past that (an erasure, a crash) never comes back, though its
// source is still uncopied, and the round deletes the source.
func TestADeletedCopyNeverComesBackAndItsSourceGoes(t *testing.T) {
	src, hook := webhooks(1)
	c, base, store := copied(t, src)
	src.failSet = 1
	err := store.Delete(t.Context(), hook[0], workflowstest.NoHolds, workflows.Event{})
	if err == nil {
		t.Error("deleting a copy whose source could not be deleted reported nothing")
	}
	if err := base.Delete(t.Context(), hook[0], workflowstest.NoHolds, workflows.Event{}); err != nil && !errors.Is(err, workflows.ErrNotFound) {
		t.Fatal(err)
	}
	src.copied = nil // the source as a crash before its mark would leave it
	round(t, c)
	if w, err := store.Workflow(t.Context(), hook[0]); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("the deleted copy came back: %+v %v", w, err)
	}
	if got := src.state(hook[0]); got != module.CopySourceGone {
		t.Errorf("source %q; want it deleted", got)
	}
	left, err := store.CopyIDs(t.Context(), uuid.UUID{}, 10)
	if err != nil || len(left) != 0 {
		t.Errorf("copies left %v %v", left, err)
	}
}

// A paused source whose copy was deleted past the module (an
// erasure, a crash) is deleted by the next round, so a rollback cannot resume it.
func TestThePausedSourceOfADeletedCopyGoesAtTheNextRound(t *testing.T) {
	src, hook := webhooks(1)
	src.hooks[0].PausedAt = &now
	c, store, _ := copied(t, src)
	if err := store.Delete(t.Context(), hook[0], workflowstest.NoHolds, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if got := src.state(hook[0]); got != module.CopySourcePaused {
		t.Fatalf("source %q before the round", got)
	}
	round(t, c)
	if got := src.state(hook[0]); got != module.CopySourceGone {
		t.Errorf("source %q; want it deleted", got)
	}
}

// pausedRule is a paused event rule, as the release before left it.
func pausedRule() (*sources, uuid.UUID) {
	id := ids(4)
	return &sources{rules: []module.CopiedRule{{
		ID: id[0], ChannelID: id[1], AgentID: id[2], CreatedBy: id[3], Name: "Triage", Kind: "message", Words: []string{"bug"},
		Instruction: "Triage it.", Paused: true, Read: "v1",
	}}}, id[0]
}

// A paused rule is copied held (sourcePaused). Deleted while
// it is copied it leaves no copy; deleted later (after a rollback) it
// takes its held copy; edited while it is copied, it is copied again as
// it is now.
func TestAPausedRuleIsCopiedHeld(t *testing.T) {
	t.Run("copied", func(t *testing.T) {
		src, id := pausedRule()
		_, store, _ := copied(t, src)
		got, err := store.Workflow(t.Context(), id)
		if err != nil || got.Enabled || got.PausedReason != workflows.ErrorSourcePaused || !workflows.Held(got) {
			t.Errorf("%+v %v; want it held as its source paused", got, err)
		}
	})
	t.Run("deleted while copied", func(t *testing.T) {
		src, id := pausedRule()
		src.onMark = func() { src.rules = nil }
		_, store, _ := copied(t, src)
		if w, err := store.Workflow(t.Context(), id); !errors.Is(err, workflows.ErrNotFound) {
			t.Errorf("%+v %v; want no copy", w, err)
		}
	})
	t.Run("deleted after a rollback", func(t *testing.T) {
		src, id := pausedRule()
		c, store, _ := copied(t, src)
		src.rules = nil
		round(t, c)
		if w, err := store.Workflow(t.Context(), id); !errors.Is(err, workflows.ErrNotFound) {
			t.Errorf("%+v %v; want the copy gone with its rule", w, err)
		}
	})
	t.Run("edited while copied", func(t *testing.T) {
		src, id := pausedRule()
		src.onMark = func() { src.rules[0].Instruction, src.rules[0].Read = "Triage it in German.", "v2" }
		store := &workflowstest.Store{}
		c := newCopy(store, src)
		if _, err := c.Copy(t.Context()); err == nil {
			t.Fatal("the copy of an edited rule reported nothing")
		}
		round(t, c)
		got, err := store.Workflow(t.Context(), id)
		if err != nil || !strings.Contains(string(got.Definition), "German") || src.state(id) != module.CopySourcePaused {
			t.Errorf("%+v %s %v, source %q; want the edited rule, held", got, got.Definition, err, src.state(id))
		}
	})
}

// A source edited while it is copied stays unmarked, firing itself; the
// next round copies it as it is now.
func TestASourceEditedWhileCopiedIsCopiedAgain(t *testing.T) {
	src, hook := webhooks(1)
	src.hooks[0].Kind, src.hooks[0].URL = integrations.KindOutgoing, "https://old.example.org/hook"
	src.onMark = func() { src.hooks[0].URL = "https://new.example.org/hook" }
	store := &workflowstest.Store{}
	c := newCopy(store, src)
	_, err := c.Copy(t.Context())
	if err == nil || src.state(hook[0]) != module.CopySourceUncopied {
		t.Fatalf("the copy of an edited source: %v, source %q", err, src.state(hook[0]))
	}
	round(t, c)
	got, err := store.Workflow(t.Context(), hook[0])
	if err != nil || !got.Enabled || !strings.Contains(string(got.Definition), "new.example.org") {
		t.Errorf("the next round: %+v %s %v; want the new URL, running", got, got.Definition, err)
	}
}

// A webhook whose owner may no longer sign in is copied held as
// ownerLost; deleted later, it takes its held copy with it.
func TestAWebhookOfAnOwnerGoneIsHeldAndGoesWithIt(t *testing.T) {
	src, hook := webhooks(1)
	src.gone = src.hooks[0].CreatedBy
	c, store, _ := copied(t, src)
	got, err := store.Workflow(t.Context(), hook[0])
	if err != nil || got.PausedReason != workflows.ErrorOwnerLost || src.state(hook[0]) != module.CopySourcePaused {
		t.Fatalf("%+v %v, source %q", got, err, src.state(hook[0]))
	}
	src.hooks = nil
	round(t, c)
	if w, err := store.Workflow(t.Context(), hook[0]); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("%+v %v; want the copy gone with its webhook", w, err)
	}
}

// A task copied for review deletes its task, as a task has no pause, and
// its copy still waits for its person.
func TestATaskCopiedForReviewWaitsThoughItsTaskWent(t *testing.T) {
	id := ids(3)
	src := &sources{tasks: []module.CopiedTask{{ID: id[0], AgentID: id[2], UserID: id[1], Instruction: "Report", Repeat: "daily", RunAt: now, Bounded: true}}}
	c, store, _ := copied(t, src)
	round(t, c)
	got, err := store.Workflow(t.Context(), id[0])
	if err != nil || got.PausedReason != workflows.ErrorReview || src.state(id[0]) != module.CopySourceGone {
		t.Errorf("%+v %v, source %q; want the copy waiting, its task gone", got, err, src.state(id[0]))
	}
}

// rotations are the Integrations a copy's token or secret rotates on.
type rotations struct{ workflows.Integrations }

func (rotations) RotateWorkflowSecret(context.Context, uuid.UUID) (string, error) {
	return "secret", nil
}

// Rotating a copy's secret writes its source's row under the copy lock
// and sets the source as the copy is.
func TestRotatingACopySetsItsSource(t *testing.T) {
	src, hook := webhooks(1)
	_, base, store := copied(t, src)
	change(t, base, hook[0], false, func(w *workflows.Workflow) { w.Enabled = false })
	r := copies.Rotating{Integrations: rotations{}, Retiring: store}
	secret, err := r.RotateWorkflowSecret(t.Context(), hook[0])
	if err != nil || secret != "secret" || src.state(hook[0]) != module.CopySourcePaused {
		t.Errorf("%q %v, source %q", secret, err, src.state(hook[0]))
	}
}

// A copy whose round ran meanwhile is no copy twice.
func TestTwoRoundsCopyOnce(t *testing.T) {
	src, _ := webhooks(1)
	c, store, _ := copied(t, src)
	before := slices.Clone(src.sets)
	round(t, c)
	got, err := store.Workflows(t.Context(), src.hooks[0].ChannelID)
	if err != nil || len(got) != 1 || !slices.Equal(src.sets, before) {
		t.Errorf("%+v %v, sets %v; want one copy, nothing set", got, err, src.sets)
	}
}

// A privileged webhook an admin made, whose copy a person who is no
// admin enabled again, comes back reaching no internal host: the
// workflow may not either, and a rollback widens nothing.
func TestAResumedWebhookReachesInternalHostsOnlyAsItsWorkflowMay(t *testing.T) {
	src, hook := webhooks(1)
	admin := src.hooks[0].CreatedBy
	src.admins = []uuid.UUID{admin}
	src.hooks[0].Kind, src.hooks[0].URL, src.hooks[0].Privileged = integrations.KindOutgoing, "https://ci.internal/hook", true
	_, _, store := copied(t, src)
	change(t, store, hook[0], false, func(w *workflows.Workflow) { w.Enabled = false })
	change(t, store, hook[0], false, func(w *workflows.Workflow) { w.Enabled = true })
	if !src.hooks[0].Privileged {
		t.Fatal("resumed by its admin, it lost its privilege")
	}
	member := uuid.NewV7()
	change(t, store, hook[0], false, func(w *workflows.Workflow) { w.Enabled = false })
	change(t, store, hook[0], false, func(w *workflows.Workflow) { w.Enabled, w.OwnerID = true, member })
	got := src.hooks[0]
	if got.Privileged || got.CreatedBy != member || src.state(hook[0]) != module.CopySourceActive {
		t.Errorf("resumed by %v: %+v; want it active as theirs, unprivileged", member, got)
	}
}

// A running copy's webhook loses its internal hosts at the next round once
// its owner is no admin, and pauses once its owner may no longer sign
// in, as the workflow will at its next run.
func TestARunningCopysSourceFollowsItsOwnersAccess(t *testing.T) {
	src, hook := webhooks(1)
	owner := src.hooks[0].CreatedBy
	src.admins = []uuid.UUID{owner}
	src.hooks[0].Kind, src.hooks[0].URL, src.hooks[0].Privileged = integrations.KindOutgoing, "https://ci.internal/hook", true
	c, _, _ := copied(t, src)
	if !src.hooks[0].Privileged {
		t.Fatal("copied for an admin, it lost its privilege")
	}
	src.admins = nil
	round(t, c)
	got := src.hooks[0]
	if got.Privileged || src.state(hook[0]) != module.CopySourceActive {
		t.Errorf("its owner no admin: %+v, %q; want it active, unprivileged", got, src.state(hook[0]))
	}
	src.gone = owner
	round(t, c)
	if got := src.state(hook[0]); got != module.CopySourcePaused {
		t.Errorf("its owner gone: %q; want it paused", got)
	}
}

// A running copy whose owner left its channel, or reads the public channel
// as no member, pauses its webhook as the integrations module's round
// does, and the round leaves it paused.
func TestARunningCopyWhoseOwnerLeftPausesItsSource(t *testing.T) {
	for name, leave := range map[string]func(*sources, uuid.UUID){
		"left":      func(s *sources, id uuid.UUID) { s.left = []uuid.UUID{id} },
		"no member": func(s *sources, id uuid.UUID) { s.outside = []uuid.UUID{id} },
	} {
		t.Run(name, func(t *testing.T) {
			src, hook := webhooks(1)
			c, _, _ := copied(t, src)
			leave(src, src.hooks[0].CreatedBy)
			src.hooks[0].PausedAt = &now // the integrations module's own round
			round(t, c)
			round(t, c)
			if got := src.state(hook[0]); got != module.CopySourcePaused {
				t.Errorf("%q; want it paused", got)
			}
		})
	}
}
