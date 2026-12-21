// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies_test

import (
	"errors"
	"log/slog"
	"slices"
	"testing"
	"uuid"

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

// Disabling a copy pauses its source and deleting it deletes the source
// at once, through the store the module uses; what bypassed it the
// round settles.
func TestDisablingOrDeletingACopyRetiresItsSource(t *testing.T) {
	for name, retiring := range map[string]bool{"at once": true, "in the round": false} {
		t.Run(name, func(t *testing.T) {
			src, hook := webhooks(2)
			base := &workflowstest.Store{}
			c := newCopy(base, src)
			if _, err := c.Copy(t.Context()); err != nil {
				t.Fatal(err)
			}
			var store workflows.Store = base
			if retiring {
				store = copies.Retiring{Store: base, Copies: c, Logger: slog.New(slog.DiscardHandler)}
			}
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
			if !retiring {
				n, err := c.Copy(t.Context())
				if err != nil || n != 2 {
					t.Fatalf("settled %d: %v", n, err)
				}
			}
			paused, pausedOK := src.retired[hook[0]]
			deleted := src.retired[hook[1]]
			if !pausedOK || paused || !deleted {
				t.Errorf("retired %v", src.retired)
			}
		})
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
