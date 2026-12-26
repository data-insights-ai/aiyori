// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

var toVersion2 = applying.UpdateRequest{Version: 2, SkillDigests: map[int]string{6: "d1"}}

// Two updates at once: the later one is refused before it writes anything,
// as is removing meanwhile, and the first one goes through.
func TestASecondUpdateWritesNothing(t *testing.T) {
	w, a := withKit(t, changes...)
	var second, removing error
	w.docs.beforeRewrite = func() {
		w.docs.beforeRewrite = nil
		_, second = w.s.Update(w.as(w.owner), a.ID, toVersion2)
		_, removing = w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
	}
	w.update(a.ID, toVersion2)
	if !errors.Is(second, templates.ErrStale) || !errors.Is(removing, templates.ErrStale) {
		t.Errorf("the second %v, removing %v", second, removing)
	}
	stored, _ := w.stored(a.ID)
	if skill := string(w.assistants.skills.files[partOf(a, "skill").ID]["SKILL.md"]); skill != "Greet everybody." || stored.Version != 2 {
		t.Errorf("the skill %q, version %d", skill, stored.Version)
	}
	if p := w.preview(a.ID, applying.UpdateRequest{}); len(only(p, applying.StateSame)) != 7 {
		t.Errorf("afterwards %+v", states(p))
	}
}

// An update gives the row back however it ends, and one whose server
// stopped holds it up for a while only.
func TestAClaimEnds(t *testing.T) {
	w, a := withKit(t, changes...)
	if _, err := w.s.Update(w.as(w.owner), a.ID, applying.UpdateRequest{Version: 1}); !errors.Is(err, templates.ErrStale) {
		t.Fatal(err)
	}
	if stored, _ := w.stored(a.ID); !stored.Claimed.IsZero() {
		t.Fatalf("refused, and still claimed at %v", stored.Claimed)
	}
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	if err := w.store.Claim(t.Context(), a, at.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Update(w.as(w.owner), a.ID, toVersion2); !errors.Is(err, templates.ErrStale) {
		t.Errorf("claimed a minute ago: %v", err)
	}
	if err := w.store.Release(t.Context(), a.ID, at.Add(-time.Minute), nil); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Claim(t.Context(), a, at.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	w.update(a.ID, toVersion2)
}

// What a person writes into a skill after the update read it stays, and
// the parts written before it are taken back.
func TestAnEditDuringAnUpdateStays(t *testing.T) {
	w, a := withKit(t, changes...)
	skill := partOf(a, "skill").ID
	w.assistants.beforeUpdate = func() {
		w.assistants.beforeUpdate = nil
		w.assistants.skills.files[skill] = map[string][]byte{"SKILL.md": []byte("Ours.")}
	}
	_, err := w.s.Update(w.as(w.owner), a.ID, toVersion2)
	part, _ := errors.AsType[*templates.PartError](err)
	if part == nil || part.Kind != "skill" || !errors.Is(err, assistant.ErrConflict) || len(part.UndoFailed) != 0 {
		t.Errorf("updated: %v", err)
	}
	if got := string(w.assistants.skills.files[skill]["SKILL.md"]); got != "Ours." {
		t.Errorf("the skill %q", got)
	}
	if got := w.assistants.all[a.Parts[0].ID].Instructions; got != "Be kind." {
		t.Errorf("the assistant %q", got)
	}
}

// So does what they write between the update's write and its undoing,
// which names the part it left.
func TestAnEditBeforeTheUndoStays(t *testing.T) {
	w, a := withKit(t, changes...)
	skill, flow := partOf(a, "skill").ID, a.Parts[3].ID
	w.docs.failsRewrite = errBroken
	w.docs.beforeRewrite = func() {
		w.assistants.skills.files[skill] = map[string][]byte{"SKILL.md": []byte("Ours.")}
		w.flows.person(flow, func(w *workflows.Workflow) { w.Name = "Ours" })
	}
	_, err := w.s.Update(w.as(w.owner), a.ID, toVersion2)
	part, _ := errors.AsType[*templates.PartError](err)
	if part == nil || !slices.Equal(part.UndoFailed, []int{6, 3}) {
		t.Errorf("updated: %v", err)
	}
	if got := string(w.assistants.skills.files[skill]["SKILL.md"]); got != "Ours." || w.flows.all[flow].Name != "Ours" {
		t.Errorf("the skill %q, the workflow %q", got, w.flows.all[flow].Name)
	}
}

// A channel somebody renamed meanwhile keeps its name, before the update
// wrote it and before it took that back.
func TestAChannelRenamedMeanwhileKeepsItsName(t *testing.T) {
	for name, undoing := range map[string]bool{"before writing": false, "before undoing": true} {
		w := newWorldOf(t, projectWith(t))
		a := w.apply(w.as(w.admin), w.project())
		w.ship(projectWith(t, "version: 1", "version: 2", "The project ", "All about "))
		room := partOf(a, "channel").ID
		rename := func() { w.channels.say(room, "ours", "Our own") }
		s := w.storeOf(hooked{Store: w.store, claimed: func() {
			if !undoing {
				w.channels.whenRead = rename
			}
		}, replacing: func() error {
			rename()
			return errBroken
		}})
		_, err := s.Update(w.as(w.admin), a.ID, applying.UpdateRequest{Version: 2})
		if undoing != errors.Is(err, errBroken) || !undoing && !errors.Is(err, chat.ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
		if w.channels.called[room] != "ours" || w.channels.topics[room] != "Our own" {
			t.Errorf("%s: %q, %q", name, w.channels.called[room], w.channels.topics[room])
		}
	}
}

// hooked is a store with what happens beside an update.
type hooked struct {
	applying.Store
	claimed   func()
	replacing func() error
}

func (h hooked) Claim(ctx context.Context, was applying.Applied, at time.Time) error {
	h.claimed()
	return h.Store.Claim(ctx, was, at)
}

func (h hooked) Replace(context.Context, applying.Applied, applying.Applied, templates.AppliedEvent) error {
	return h.replacing()
}

// Undoing leaves an untouched document and data set untouched: the next
// update writes them, and removing takes the document.
func TestUndoneContentIsStillTheTemplates(t *testing.T) {
	replace := append(slices.Clone(changes), "name: Figures", "name: Numbers")
	for name, fail := range map[string]func(*world){
		"the store failed":           func(w *world) { w.store.Fails = errBroken },
		"the document itself failed": func(w *world) { w.docs.failsRewrite, w.docs.failsLate = errBroken, true },
	} {
		w, a := withKit(t, replace...)
		set, doc := partOf(a, "dataset").ID, partOf(a, "document").ID
		before := states(w.preview(a.ID, applying.UpdateRequest{}))
		if before["dataset"][0] != applying.StateChanged || before["document"][0] != applying.StateChanged {
			t.Fatalf("%s: before %v", name, before)
		}
		fail(w)
		if _, err := w.s.Update(w.as(w.owner), a.ID, toVersion2); !errors.Is(err, errBroken) {
			t.Fatalf("%s: %v", name, err)
		}
		w.docs.failsRewrite = nil
		if got := w.sets.all[set]; got.Name != "Figures" || len(got.Columns) != 2 {
			t.Errorf("%s: the data set %+v", name, got)
		}
		after := states(w.preview(a.ID, applying.UpdateRequest{}))
		if after["dataset"][0] != applying.StateChanged || after["document"][0] != applying.StateChanged {
			t.Errorf("%s: after the undo %v", name, after)
		}
		w.update(a.ID, toVersion2)
		if w.sets.all[set].Name != "Numbers" {
			t.Errorf("%s: updated again %+v", name, w.sets.all[set])
		}
		if _, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{}); err != nil {
			t.Fatal(err)
		}
		if _, there := w.docs.all[doc]; there {
			t.Errorf("%s: the document stayed", name)
		}
	}
}

// What a person had edited stays edited when overwriting it is undone.
func TestAnUndoneOverwriteStaysEdited(t *testing.T) {
	w, a := withKit(t, changes...)
	doc := partOf(a, "document").ID
	w.docs.rewritten = map[uuid.UUID]time.Time{doc: written.Add(time.Hour)}
	w.store.Fails = errBroken
	r := toVersion2
	r.Overwrite = []uuid.UUID{doc}
	if _, err := w.s.Update(w.as(w.owner), a.ID, r); !errors.Is(err, errBroken) {
		t.Fatal(err)
	}
	if got := states(w.preview(a.ID, applying.UpdateRequest{}))["document"][0]; got != applying.StateEdited {
		t.Errorf("the document is %s", got)
	}
}

// Undoing sends whether a workflow runs only where it has to: one stopped
// meanwhile stays stopped with its reason, one of another person that was
// not enabled is named as the caller's now.
func TestAnUndoStartsNoStoppedWorkflow(t *testing.T) {
	for name, c := range map[string]struct {
		theirs, enabled bool
		says            string
	}{
		"the caller's":              {enabled: true},
		"another's":                 {theirs: true, enabled: true, says: "are turned off until someone enables them"},
		"another's, not enabled":    {theirs: true, says: "parts [3], which are not enabled, belonged to someone else"},
		"the caller's, not enabled": {},
	} {
		w, a := withKit(t, changes...)
		id := a.Parts[3].ID
		w.flows.person(id, func(f *workflows.Workflow) {
			f.Enabled = c.enabled
			if c.theirs {
				f.OwnerID = w.member
			}
		})
		w.docs.failsRewrite = errBroken
		w.docs.beforeRewrite = func() {
			w.flows.person(id, func(f *workflows.Workflow) { f.Enabled, f.PausedReason = false, workflows.ErrorReview })
		}
		_, err := w.s.Update(w.as(w.owner), a.ID, toVersion2)
		if !errors.Is(err, errBroken) || !strings.Contains(err.Error(), c.says) || c.says == "" && strings.Contains(err.Error(), "someone else") {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.flows.all[id]; got.Enabled || got.PausedReason != workflows.ErrorReview || !strings.Contains(string(got.Definition), "Hello.") {
			t.Errorf("%s: enabled %v, paused %q, %s", name, got.Enabled, got.PausedReason, got.Definition)
		}
	}
}

// A removal claims the row as an update does, so that none adds parts
// beside it, and gives it back when it fails.
func TestAnUpdateDuringARemovalWritesNothing(t *testing.T) {
	w, a := withKit(t, "  - kind: dataset", secondWorkflow+"  - kind: dataset")
	var beside error
	w.flows.failsDelete = errBroken
	w.flows.beforeDelete = func() {
		w.flows.beforeDelete = nil
		_, beside = w.s.Update(w.as(w.owner), a.ID, applying.UpdateRequest{Version: 2})
	}
	if _, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{}); !errors.Is(err, errBroken) {
		t.Fatalf("removed: %v", err)
	}
	if !errors.Is(beside, templates.ErrStale) || w.flows.count() != 2 {
		t.Errorf("updated beside it: %v, %d workflows", beside, w.flows.count())
	}
	if stored, _ := w.stored(a.ID); !stored.Claimed.IsZero() {
		t.Errorf("still claimed at %v", stored.Claimed)
	}
	w.flows.failsDelete = nil
	if _, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{}); err != nil || w.store.Len() != 0 {
		t.Errorf("removed again: %v, %d stored", err, w.store.Len())
	}
}

// A document that keeps the template's new title after a failure is named
// as not undone.
func TestATitleThatStaysIsNamed(t *testing.T) {
	w, a := withKit(t, changes...)
	w.docs.failsRewrite = errors.Join(documents.ErrChanged, documents.ErrNotUndone)
	_, err := w.s.Update(w.as(w.owner), a.ID, toVersion2)
	part, _ := errors.AsType[*templates.PartError](err)
	if part == nil || !slices.Equal(part.UndoFailed, []int{5}) || !errors.Is(err, documents.ErrChanged) {
		t.Errorf("updated: %v", err)
	}
}
