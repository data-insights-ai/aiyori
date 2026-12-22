// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

const hookPost = `{"trigger":{"kind":"webhook"},"steps":[{"id":"p","kind":"post","text":"hi"}]}`

// orphanedNotices are the notices of a lost owner in the workflow's
// channel, those to its other owners.
func (w *world) orphanedNotices(wf workflows.Workflow) int {
	n := 0
	for _, r := range w.noticesFrom(workflows.SourceWorkflowPaused) {
		if r.ChannelID == wf.ChannelID && r.Recipients[0].UserID != w.owner {
			n++
		}
	}
	return n
}

// A channel's workflow whose owner is disabled or gone from the channel
// pauses at once, and the channel's other owners hear that it waits for
// one of them; an event heard twice pauses nothing more.
func TestAWorkflowPausesWithItsLostOwner(t *testing.T) {
	for name, lose := range map[string]func(*world) error{
		"disabled": func(w *world) error {
			w.accounts.disable(w.owner)
			return w.orphans.OwnerDisabled(t.Context(), w.owner)
		},
		"removed": func(w *world) error {
			w.chat.leave(w.channel, w.owner)
			return w.orphans.OwnerLeft(t.Context(), w.channel, w.owner)
		},
		"left a public channel": func(w *world) error {
			w.chat.kinds = map[uuid.UUID]chat.Kind{w.channel: chat.KindPublic}
			w.chat.leave(w.channel, w.owner)
			return w.orphans.OwnerLeft(t.Context(), w.channel, w.owner)
		},
		"missed by the events": func(w *world) error {
			w.accounts.disable(w.owner)
			_, err := w.orphans.PauseOrphaned(t.Context())
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.chat.members[w.channel][w.other] = chat.RoleOwner
			wf := w.create(hookPost)
			w.received(wf, `{}`)
			account := w.chat.posted()[0].author
			for range 2 {
				if err := lose(w); err != nil {
					t.Fatal(err)
				}
			}
			got, err := w.store.Workflow(t.Context(), wf.ID)
			if err != nil || got.Enabled || got.PausedReason != workflows.ErrorOwnerLost {
				t.Errorf("the workflow: %+v %v", got, err)
			}
			if n := w.orphanedNotices(wf); n != 1 {
				t.Errorf("%d notices to the other owner", n)
			}
			if w.chat.isMember(w.channel, account) {
				t.Error("its account stays in the channel")
			}
		})
	}
}

// What an owner still may keeps working: their workflows of other
// channels when they leave one, and an admin's where they are no member.
func TestAWorkflowKeepsWorkingWhileItsOwnerMayAct(t *testing.T) {
	w := newWorld(t)
	wf := w.create(hookPost)
	if err := w.orphans.OwnerLeft(t.Context(), w.second, w.owner); err != nil {
		t.Fatal(err)
	}
	w.chat.kinds = map[uuid.UUID]chat.Kind{w.channel: chat.KindPublic}
	w.chat.leave(w.channel, w.owner)
	w.accounts.admins = map[uuid.UUID]bool{w.owner: true}
	if err := w.orphans.OwnerLeft(t.Context(), w.channel, w.owner); err != nil {
		t.Fatal(err)
	}
	if n, err := w.orphans.PauseOrphaned(t.Context()); err != nil || n != 0 {
		t.Errorf("the round paused %d: %v", n, err)
	}
	if got, err := w.store.Workflow(t.Context(), wf.ID); err != nil || !got.Enabled {
		t.Errorf("paused: %+v %v", got, err)
	}
}

// A person's own workflow pauses with their account and not before.
func TestAPersonsWorkflowPausesWithTheirAccount(t *testing.T) {
	w := newWorld(t)
	wf := w.own(`{"trigger":{"kind":"schedule","times":["10:00"],"timeZone":"UTC"},"steps":[{"id":"p","kind":"post","place":"` +
		w.channel.String() + `","text":"hi"}]}`)
	if n, err := w.orphans.PauseOrphaned(t.Context()); err != nil || n != 0 {
		t.Errorf("the round paused %d: %v", n, err)
	}
	w.accounts.disable(w.owner)
	if err := w.orphans.OwnerDisabled(t.Context(), w.owner); err != nil {
		t.Fatal(err)
	}
	if got, err := w.store.Workflow(t.Context(), wf.ID); err != nil || got.Enabled || got.PausedReason != workflows.ErrorOwnerLost {
		t.Errorf("the workflow: %+v %v", got, err)
	}
}

// A run that waits when its owner is lost ends at its next wake, and its
// account closes the buttons it posted before it leaves the channel.
func TestALostOwnersOpenQuestionCloses(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startAsk(askThen(quoted(w.member), ""))
	account := w.chat.posted()[0].author
	w.accounts.disable(w.owner)
	if err := w.orphans.OwnerDisabled(t.Context(), w.owner); err != nil {
		t.Fatal(err)
	}
	if !w.chat.isMember(w.channel, account) {
		t.Fatal("the account left before its question closed")
	}
	if err := w.runs.Answered(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	r, err := w.store.Run(t.Context(), run)
	if err != nil || r.State != workflows.RunFailed || r.Error != workflows.ErrorOwnerLost {
		t.Errorf("run %+v %v", r, err)
	}
	if !w.chat.askOf(msg).closed || w.chat.isMember(w.channel, account) {
		t.Errorf("closed %v, still a member %v", w.chat.askOf(msg).closed, w.chat.isMember(w.channel, account))
	}
}

// An erased account is told nothing, neither of the pause its
// account.disabled makes nor of a run that fails for want of its owner: a
// notice could be stored after the deletion cleared theirs. A disabled
// person, who may come back, is told.
func TestAnErasedOwnerIsToldNothing(t *testing.T) {
	for name, erased := range map[string]bool{"erased": true, "disabled": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.chat.members[w.channel][w.other] = chat.RoleOwner
			paused := w.create(hookPost)
			failing := w.create(hookPost)
			if err := w.runs.WebhookReceived(t.Context(), failing.ID, w.integrations.Receive(failing.ID, `{}`)); err != nil {
				t.Fatal(err)
			}
			w.accounts.disable(w.owner)
			w.accounts.erased = map[uuid.UUID]bool{w.owner: erased}
			w.work()
			if err := w.orphans.OwnerDisabled(t.Context(), w.owner); err != nil {
				t.Fatal(err)
			}
			for _, source := range []notify.Source{workflows.SourceWorkflowPaused, workflows.SourceWorkflowRunFailed} {
				toOwner := slices.ContainsFunc(w.noticesFrom(source), func(r notify.Request) bool { return r.Recipients[0].UserID == w.owner })
				if toOwner == erased {
					t.Errorf("%s: the owner is told: %v", source, toOwner)
				}
			}
			if w.orphanedNotices(paused) == 0 {
				t.Error("the other owner heard nothing")
			}
		})
	}
}
