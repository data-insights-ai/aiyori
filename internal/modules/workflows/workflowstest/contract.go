// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// StoreContract is what every workflows.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) workflows.Store) {
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	newWorkflow := func(channel, owner uuid.UUID, name string) workflows.Workflow {
		return workflows.Workflow{
			ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: channel, OwnerID: owner, Name: name, Enabled: true,
			Version: 1, Definition: []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`),
			CreatedAt: at, UpdatedAt: at,
		}
	}
	t.Run("a name once per channel, and a limit per channel", func(t *testing.T) { namesAndLimit(t, open(t), newWorkflow) })
	t.Run("a failed transaction leaves nothing", func(t *testing.T) { rolledBack(t, open(t), newWorkflow) })
	t.Run("a built-in workflow takes no place of the channel's", func(t *testing.T) { builtIn(t, open(t), newWorkflow) })
	t.Run("a new version only from the version read, newest first", func(t *testing.T) { versions(t, open(t), newWorkflow, at) })
	t.Run("erasing the owner pauses and unnames, deleting removes", func(t *testing.T) { erasing(t, open(t), newWorkflow) })
	t.Run("a change from a state replaced meanwhile is refused", func(t *testing.T) { staleState(t, open(t), newWorkflow) })
	t.Run("a definition of the largest size is kept", func(t *testing.T) { largest(t, open(t), newWorkflow) })
	t.Run("a pause keeps its reason until a change of state", func(t *testing.T) { pausedReason(t, open(t), newWorkflow) })
	t.Run("the workspace's workflows by id after a cursor", func(t *testing.T) { all(t, open(t), newWorkflow) })
	t.Run("a policy only from the version stored", func(t *testing.T) { policy(t, open(t)) })
	t.Run("a channel's limits only from the version stored", func(t *testing.T) { channelLimits(t, open(t), at) })
	t.Run("the enabled workflows of a command", func(t *testing.T) { commanded(t, open(t), newWorkflow) })
	t.Run("a version's confirmations, and the step of a posted message", func(t *testing.T) { confirmed(t, open(t), newWorkflow) })
	t.Run("a version waits for its confirmer while a run of it is open", func(t *testing.T) { waitsToConfirm(t, open(t)) })
	t.Run("a person's copy waits for their review", func(t *testing.T) { reviewed(t, open(t), newWorkflow) })
	t.Run("a copy keeps its source's limits until a version is written", func(t *testing.T) { copyLimited(t, open(t), newWorkflow) })
	t.Run("a deleted copy stays deleted until its source is", func(t *testing.T) { buried(t, open(t), newWorkflow) })
	t.Run("a held copy dropped with its source, never one that ran", func(t *testing.T) { dropped(t, open(t), newWorkflow) })
	t.Run("a person's own workflows: theirs alone, counted per person, erased with them", func(t *testing.T) {
		personal(t, open(t), newWorkflow)
	})
	t.Run("a legal hold keeps the runs of a deleted workflow", func(t *testing.T) { deletedUnderHold(t, open(t)) })
	t.Run("a deleted workflow's held open runs end as canceled", func(t *testing.T) { openHeldRunsEnd(t, open(t)) })
	t.Run("held deleted workflows never stop the purge of those behind", func(t *testing.T) { purgedBehindHeld(t, open(t)) })
	t.Run("a legal hold keeps the runs of an erased person's own workflow", func(t *testing.T) { erasedUnderHold(t, open(t)) })
	t.Run("a person's own workflow's trigger is armed everywhere", func(t *testing.T) { personArmed(t, open(t)) })
	t.Run("a person's own runs are not among the busiest", func(t *testing.T) { personNotBusiest(t, open(t)) })
	draftContract(t, open, newWorkflow)
}

// maker returns a workflow of a channel and owner, at version 1.
type maker func(channel, owner uuid.UUID, name string) workflows.Workflow

func namesAndLimit(t *testing.T, s workflows.Store, newWorkflow maker) {
	channel, owner := uuid.NewV7(), uuid.NewV7()
	w := newWorkflow(channel, owner, "Standup")
	if err := s.Insert(t.Context(), w, 2, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	err := s.Insert(t.Context(), newWorkflow(channel, owner, "Standup"), 2, workflows.Event{})
	if !errors.Is(err, workflows.ErrNameTaken) {
		t.Errorf("a taken name: %v", err)
	}
	if err := s.Insert(t.Context(), newWorkflow(uuid.NewV7(), owner, "Standup"), 2, workflows.Event{}); err != nil {
		t.Errorf("the name in another channel: %v", err)
	}
	triage := newWorkflow(channel, owner, "Triage")
	if err := s.Insert(t.Context(), triage, 2, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	err = s.Insert(t.Context(), newWorkflow(channel, owner, "Third"), 2, workflows.Event{})
	if !errors.Is(err, workflows.ErrConflict) || errors.Is(err, workflows.ErrNameTaken) {
		t.Errorf("past the limit: %v", err)
	}
	renamed := triage
	renamed.Name, renamed.Version = "Standup", 2
	err = s.Update(t.Context(), renamed, triage, false, owner, workflows.Event{})
	if !errors.Is(err, workflows.ErrNameTaken) || errors.Is(err, workflows.ErrStale) {
		t.Errorf("renamed to a taken name: %v", err)
	}
	got, err := s.Workflows(t.Context(), channel)
	if err != nil || len(got) != 2 || got[0].ID != w.ID || !jsontext.Value(got[0].Definition).IsValid() {
		t.Errorf("the channel's workflows: %+v %v", got, err)
	}
}

func rolledBack(t *testing.T, s workflows.Store, newWorkflow maker) {
	kept, lost, failed := newWorkflow(uuid.NewV7(), uuid.NewV7(), "Kept"), newWorkflow(uuid.NewV7(), uuid.NewV7(), "Lost"), errors.New("failed")
	for _, c := range []struct {
		w    workflows.Workflow
		then error
		want error
	}{{kept, nil, nil}, {lost, failed, workflows.ErrNotFound}} {
		err := s.InTx(t.Context(), func(ctx context.Context) error {
			if err := s.Insert(ctx, c.w, 50, workflows.Event{}); err != nil {
				return err
			}
			return c.then
		})
		if !errors.Is(err, c.then) {
			t.Errorf("%s: %v, want %v", c.w.Name, err, c.then)
		}
		if _, err := s.Workflow(t.Context(), c.w.ID); !errors.Is(err, c.want) {
			t.Errorf("%s afterwards: %v, want %v", c.w.Name, err, c.want)
		}
	}
}

func versions(t *testing.T, s workflows.Store, newWorkflow maker, at time.Time) {
	w := newWorkflow(uuid.NewV7(), uuid.NewV7(), "Standup")
	if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	editor := uuid.NewV7()
	next := w
	next.Version, next.Name, next.UpdatedAt = 2, "Daily", at.Add(time.Minute)
	next.Definition = []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"b","kind":"wait","minutes":2}]}`)
	if err := s.Update(t.Context(), next, w, true, editor, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(t.Context(), next, w, true, editor, workflows.Event{}); !errors.Is(err, workflows.ErrStale) {
		t.Errorf("from a stale version: %v", err)
	}
	got, err := s.Workflow(t.Context(), w.ID)
	if err != nil || got.Version != 2 || got.Name != "Daily" {
		t.Errorf("after the update: %+v %v", got, err)
	}
	versions, err := s.Versions(t.Context(), w.ID, 0, 10)
	if err != nil || len(versions) != 2 || versions[0].Number != 2 || versions[0].CreatedBy != editor || versions[1].CreatedBy != w.OwnerID {
		t.Fatalf("versions: %+v %v", versions, err)
	}
	older, err := s.Versions(t.Context(), w.ID, 2, 10)
	if err != nil || len(older) != 1 || older[0].Number != 1 {
		t.Errorf("before 2: %+v %v", older, err)
	}
}

func erasing(t *testing.T, s workflows.Store, newWorkflow maker) {
	owner := uuid.NewV7()
	w := newWorkflow(uuid.NewV7(), owner, "Standup")
	if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	off := newWorkflow(w.ChannelID, owner, "Retro")
	off.Enabled = false
	if err := s.Insert(t.Context(), off, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	owned, err := s.OwnedBy(t.Context(), owner)
	if err != nil || len(owned) != 2 {
		t.Fatalf("owned: %+v %v", owned, err)
	}
	written, err := s.VersionsBy(t.Context(), owner)
	if err != nil || len(written) != 2 || written[0].WorkflowID != w.ID || written[0].Number != 1 {
		t.Fatalf("written: %+v %v", written, err)
	}
	at := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	paused, _, err := s.ErasePerson(t.Context(), owner, at, NoHolds)
	if err != nil || len(paused) != 1 || paused[0].ID != w.ID {
		t.Fatalf("only the enabled workflow is paused: %+v %v", paused, err)
	}
	got, err := s.Workflow(t.Context(), off.ID)
	if err != nil || got.OwnerID != (uuid.UUID{}) || !got.UpdatedAt.Equal(at) {
		t.Errorf("the disabled workflow still names the person, or did not change: %+v %v", got, err)
	}
	versions, err := s.Versions(t.Context(), w.ID, 0, 10)
	if err != nil || versions[0].CreatedBy != (uuid.UUID{}) {
		t.Errorf("the version still names the person: %+v %v", versions, err)
	}
	written, err = s.VersionsBy(t.Context(), owner)
	if err != nil || len(written) != 0 {
		t.Errorf("versions written after erasure: %+v %v", written, err)
	}
	if err := s.Delete(t.Context(), w.ID, NoHolds, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Workflow(t.Context(), w.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("after the delete: %v", err)
	}
}

// staleState has two changes computed from one read: the first disables
// the workflow, the second, a rename, would write the read state's
// enabled back; it is refused although the version did not change.
func staleState(t *testing.T, s workflows.Store, newWorkflow maker) {
	w := newWorkflow(uuid.NewV7(), uuid.NewV7(), "Standup")
	if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	disabled := w
	disabled.Enabled = false
	if err := s.Update(t.Context(), disabled, w, false, w.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	renamed := w
	renamed.Name = "Daily"
	err := s.Update(t.Context(), renamed, w, false, w.OwnerID, workflows.Event{})
	if !errors.Is(err, workflows.ErrStale) {
		t.Errorf("a change from a stale read: %v", err)
	}
	got, err := s.Workflow(t.Context(), w.ID)
	if err != nil || got.Enabled || got.Name != "Standup" {
		t.Errorf("after the refused change: %+v %v", got, err)
	}
}

func pausedReason(t *testing.T, s workflows.Store, newWorkflow maker) {
	w := newWorkflow(uuid.NewV7(), uuid.NewV7(), "Standup")
	if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	paused := w
	paused.Enabled, paused.PausedReason = false, workflows.ErrorPlaceLost
	if err := s.Update(t.Context(), paused, w, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Workflow(t.Context(), w.ID)
	if err != nil || got.PausedReason != workflows.ErrorPlaceLost {
		t.Fatalf("after the pause: %+v %v", got, err)
	}
	listed, err := s.Workflows(t.Context(), w.ChannelID)
	if err != nil || len(listed) != 1 || listed[0].PausedReason != workflows.ErrorPlaceLost {
		t.Errorf("the channel's list: %+v %v", listed, err)
	}
	enabled := got
	enabled.Enabled, enabled.PausedReason = true, ""
	if err := s.Update(t.Context(), enabled, got, false, w.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	got, err = s.Workflow(t.Context(), w.ID)
	if err != nil || got.PausedReason != "" {
		t.Errorf("after enabling it again: %+v %v", got, err)
	}
	// The release before knows no reason and enables a workflow without
	// clearing it: an enabled workflow reads as paused for none.
	lingering := got
	lingering.PausedReason = workflows.PauseFailures
	if err := s.Update(t.Context(), lingering, got, false, w.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	got, err = s.Workflow(t.Context(), w.ID)
	if err != nil || !got.Enabled || got.PausedReason != "" {
		t.Errorf("an enabled workflow with a reason left: %+v %v", got, err)
	}
	listed, err = s.All(t.Context(), uuid.UUID{}, 10)
	if err != nil || len(listed) == 0 || listed[0].PausedReason != "" {
		t.Errorf("the workspace's list of it: %+v %v", listed, err)
	}
	erased, _, err := s.ErasePerson(t.Context(), w.OwnerID, w.UpdatedAt.Add(time.Hour), NoHolds)
	if err != nil || len(erased) != 1 {
		t.Fatal(erased, err)
	}
	got, err = s.Workflow(t.Context(), w.ID)
	if err != nil || got.PausedReason != workflows.ErrorOwnerLost {
		t.Errorf("after its owner was erased: %+v %v", got, err)
	}
}

func all(t *testing.T, s workflows.Store, newWorkflow maker) {
	var ids []uuid.UUID
	for _, name := range []string{"A", "B", "C"} {
		w := newWorkflow(uuid.NewV7(), uuid.NewV7(), name)
		if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.ID)
	}
	first, err := s.All(t.Context(), uuid.UUID{}, 2)
	if err != nil || len(first) != 2 || first[0].ID != ids[0] || first[1].ID != ids[1] {
		t.Fatalf("the first page: %+v %v", first, err)
	}
	rest, err := s.All(t.Context(), ids[1], 2)
	if err != nil || len(rest) != 1 || rest[0].ID != ids[2] || !jsontext.Value(rest[0].Definition).IsValid() {
		t.Errorf("after the cursor: %+v %v", rest, err)
	}
}

// largest keeps a definition of definition.MaxBytes made of short items,
// which a database printing JSON with spaces stores larger than it came.
func largest(t *testing.T, s workflows.Store, newWorkflow maker) {
	w := newWorkflow(uuid.NewV7(), uuid.NewV7(), "Large")
	head, tail := `{"trigger":{"kind":"member"},"steps":[],"pad":[`, `]}`
	pad := strings.Repeat("1,", (definition.MaxBytes-len(head)-len(tail))/2)
	w.Definition = []byte(head + strings.TrimSuffix(pad, ",") + tail)
	err := s.Insert(t.Context(), w, 50, workflows.Event{})
	if err != nil {
		t.Errorf("a definition of %d bytes: %v", len(w.Definition), err)
	}
}

// commanded: the enabled workflows whose current version's trigger is the
// command, of either scope; a disabled one, another command and an
// earlier version's command are not.
func commanded(t *testing.T, s workflows.Store, newWorkflow maker) {
	name := "c" + strings.ReplaceAll(uuid.NewV7().String()[24:], "-", "")
	def := []byte(`{"trigger":{"kind":"command","command":"` + name + `"},"steps":[{"id":"a","kind":"post","text":"Hi"}]}`)
	channel := uuid.NewV7()
	own := newWorkflow(channel, uuid.NewV7(), "Own")
	own.Definition = def
	disabled := newWorkflow(channel, uuid.NewV7(), "Disabled")
	disabled.Definition, disabled.Enabled = def, false
	changed := newWorkflow(channel, uuid.NewV7(), "Changed")
	changed.Definition = def
	for _, w := range []workflows.Workflow{own, disabled, changed} {
		if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	next := changed
	next.Version, next.Definition = 2, []byte(`{"trigger":{"kind":"command","command":"other"},"steps":[{"id":"a","kind":"post","text":"Hi"}]}`)
	if err := s.Update(t.Context(), next, changed, true, changed.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	space := workspaceWorkflow(t, s, string(def))
	got, err := s.Commanded(t.Context(), name)
	ids := make([]uuid.UUID, len(got))
	for i, w := range got {
		ids[i] = w.ID
	}
	if err != nil || len(ids) != 2 || !slices.Contains(ids, own.ID) || !slices.Contains(ids, space.ID) {
		t.Errorf("commanded: %v %v", ids, err)
	}
	// The workspace workflow's command, once; the channels' "other" not.
	names, err := s.WorkspaceCommandNames(t.Context())
	if err != nil || !slices.Equal(names, []string{name}) {
		t.Errorf("workspace commands: %v %v", names, err)
	}
}

// builtIn keeps what is built in, once per channel whatever its name, in
// no place of those the channel holds.
func builtIn(t *testing.T, s workflows.Store, newWorkflow maker) {
	channel, owner := uuid.NewV7(), uuid.NewV7()
	standup, upkeep := newWorkflow(channel, owner, "Standup"), newWorkflow(channel, owner, "Channel upkeep")
	upkeep.BuiltIn = workflows.BuiltInUpkeep
	for _, w := range []workflows.Workflow{standup, upkeep} {
		if err := s.Insert(t.Context(), w, 1, workflows.Event{}); err != nil {
			t.Fatalf("%s: %v", w.Name, err)
		}
	}
	err := s.Insert(t.Context(), newWorkflow(channel, owner, "Triage"), 1, workflows.Event{})
	if !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("past the limit: %v", err)
	}
	second := newWorkflow(channel, owner, "Channel upkeep (2)")
	second.BuiltIn = workflows.BuiltInUpkeep
	err = s.Insert(t.Context(), second, 1, workflows.Event{})
	if !errors.Is(err, workflows.ErrBuiltInTaken) {
		t.Errorf("a second one under another name: %v", err)
	}
	next := upkeep
	next.Version, next.Enabled = 2, false
	if err := s.Update(t.Context(), next, upkeep, true, owner, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Workflow(t.Context(), upkeep.ID)
	if err != nil || got.BuiltIn != workflows.BuiltInUpkeep || got.Version != 2 {
		t.Errorf("stored: %+v %v", got, err)
	}
	list, err := s.Workflows(t.Context(), channel)
	if err != nil || len(list) != 2 || list[0].BuiltIn != "" || list[1].BuiltIn != workflows.BuiltInUpkeep {
		t.Errorf("the channel's: %+v %v", list, err)
	}
}
