// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package observing_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// A disabled observer, alone or with its owner, ends observe mode in
// every channel it observed, with channel.updated; others stay.
func TestADisabledObserverEndsObserveMode(t *testing.T) {
	a := assistants.NewAnswers(t)
	admin := a.WorkspaceAdmin(t)
	if _, err := a.SetMode(admin, chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	random, err := a.Channels.CreateChannel(a.Ada, channels.NewChannel{Name: "random", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Channels.AddMember(a.Ada, random.ID, a.Bot); err != nil {
		t.Fatal(err)
	}
	set := chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}
	if _, err := a.Channels.UpdateChannel(admin, random.ID, channels.ChannelChange{Assistant: &set}); err != nil {
		t.Fatal(err)
	}
	a.Store.Events()
	if err := a.Observing.EndObserving(t.Context(), a.Bot); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{a.General, random.ID} {
		if c, _ := a.Service.Channel(a.Ada, id); c.AssistantMode != chat.AssistantMention || c.ObserverID != (uuid.UUID{}) {
			t.Errorf("after disabling: %+v", c.Channel)
		}
	}
	if n := chattest.CountEvents(a.Store.Events(), chat.ChannelUpdated); n != 2 {
		t.Errorf("%d channel.updated, want 2", n)
	}
	// The relay may send it again: nothing more happens.
	if err := a.Observing.EndObserving(t.Context(), a.Bot); err != nil || chattest.CountEvents(a.Store.Events(), chat.ChannelUpdated) != 0 {
		t.Errorf("again: %v", err)
	}
}

// A paused observer reads no new message until the pause ends, which it
// does on its own; readers hear of the pause, and only the observer
// pauses.
func TestAPausedObserverReadsAgainWhenThePauseEnds(t *testing.T) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	a := assistants.NewAnswers(t, chat.WithClock(func() time.Time { return now }))
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	until := now.Add(20 * time.Minute)
	if err := a.Observing.PauseObserving(a.Ada, a.General, chat.ObservePause{Until: until, Reason: chat.PauseCap}, nil); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("someone else pauses: %v", err)
	}
	a.Store.Events()
	if err := a.Observing.PauseObserving(a.As(a.Bot), a.General, chat.ObservePause{Until: until, Reason: chat.PauseCap}, nil); err != nil {
		t.Fatal(err)
	}
	if n := chattest.CountEvents(a.Store.Events(), chat.ChannelUpdated); n != 1 {
		t.Errorf("%d channel.updated", n)
	}
	err := a.Observing.PauseObserving(a.As(a.Bot), a.General, chat.ObservePause{Until: now.Add(time.Minute), Reason: chat.PauseCap}, nil)
	if err != nil || chattest.CountEvents(a.Store.Events(), chat.ChannelUpdated) != 0 {
		t.Errorf("a shorter pause changed it: %v", err)
	}
	if c, _ := a.Service.Channel(a.Bob, a.General); !c.ObservePause.Until.Equal(until) {
		t.Errorf("paused until %v", c.ObservePause.Until)
	}
	a.Post(t, a.Ada, a.General, "Anyone?", uuid.UUID{})
	if got := a.Store.Observed(); len(got) != 0 {
		t.Errorf("read while paused: %+v", got)
	}
	now = until
	a.Post(t, a.Ada, a.General, "Anyone now?", uuid.UUID{})
	if got := a.Store.Observed(); len(got) != 1 {
		t.Errorf("after the pause: %d jobs", len(got))
	}
}

// pausedRequests are the requests to tell someone of a pause for billing.
func pausedRequests(a *assistants.Answers) []notify.Request {
	var out []notify.Request
	for _, m := range a.Store.Notices() {
		if r, ok := m.(notify.Request); ok && r.Recipients[0].Source == notify.Source("observerPaused") {
			out = append(out, r)
		}
	}
	return out
}

// A pause for billing tells the admins once per channel, reason and
// month; in a private channel no admin is a member of, its owners too. A
// pause at a cap tells no one.
func TestABillingPauseTellsAdminsAndOwnersOfAPrivateChannel(t *testing.T) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	a := assistants.NewAnswers(t, chat.WithClock(func() time.Time { return now }))
	// ada was an admin when she set it; the admin told now is not a member.
	adaAdmin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: a.AdaID, Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	set := chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}
	if _, err := a.Channels.UpdateChannel(adaAdmin, a.Design, channels.ChannelChange{Assistant: &set}); err != nil {
		t.Fatal(err)
	}
	admin := uuid.NewV7()
	a.Store.Notices()
	err := a.Observing.PauseObserving(a.As(a.Bot), a.Design, chat.ObservePause{Until: now.Add(time.Minute), Reason: chat.PauseCap}, []uuid.UUID{admin})
	if err != nil || len(pausedRequests(a)) != 0 {
		t.Errorf("a cap told someone: %v", err)
	}
	for range 2 {
		p := chat.ObservePause{Until: now.Add(time.Hour), Reason: chat.PauseBilling, RefusedAt: now.Add(time.Second)}
		if err := a.Observing.PauseObserving(a.As(a.Bot), a.Design, p, []uuid.UUID{admin}); err != nil {
			t.Fatal(err)
		}
	}
	told := map[uuid.UUID]uuid.UUID{}
	for _, r := range pausedRequests(a) {
		if prev, ok := told[r.Recipients[0].UserID]; ok && prev != r.ID {
			t.Errorf("%v told twice under other ids", r.Recipients[0].UserID)
		}
		told[r.Recipients[0].UserID] = r.ID
	}
	if len(told) != 2 || told[admin] == (uuid.UUID{}) || told[a.AdaID] == (uuid.UUID{}) {
		t.Errorf("told %v, want the admin and ada, the owner", told)
	}
}

// Lifting ends pauses for billing only, of the channel named: a pause at
// a cap stays, and another channel's pause too.
func TestLiftingEndsOnlyThePausesForBilling(t *testing.T) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	a := assistants.NewAnswers(t, chat.WithClock(func() time.Time { return now }))
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	pause := func(r chat.PauseReason) {
		t.Helper()
		p := chat.ObservePause{Until: now.Add(time.Hour), Reason: r, RefusedAt: now.Add(time.Second)}
		if err := a.Observing.PauseObserving(a.As(a.Bot), a.General, p, nil); err != nil {
			t.Fatal(err)
		}
	}
	paused := func() chat.ObservePause {
		c, _ := a.Service.Channel(a.Bob, a.General)
		return c.ObservePause
	}
	pause(chat.PauseCap)
	if err := a.Observing.LiftBillingPauses(a.Ada, uuid.UUID{}, uuid.UUID{}); err != nil || paused().Reason != chat.PauseCap {
		t.Errorf("a cap was lifted: %v", err)
	}
	now = now.Add(2 * time.Hour)
	pause(chat.PauseSpendingLimit)
	a.Store.Events()
	if err := a.Observing.LiftBillingPauses(a.Ada, a.Design, uuid.UUID{}); err != nil || !paused().Paused(now) {
		t.Errorf("another channel's change lifted it: %v", err)
	}
	err := a.Observing.LiftBillingPauses(a.Ada, a.General, a.Bot)
	if err != nil || paused().Paused(now) || chattest.CountEvents(a.Store.Events(), chat.ChannelUpdated) != 1 {
		t.Errorf("still %+v: %v", paused(), err)
	}
}

// A refusal of billing that a lift overtook pauses no more: billing
// refused at the limit, an admin raised it and the pause lifted, then
// the stale refusal arrives. One after the lift pauses, and a cap pauses
// whatever the lift.
func TestARefusalFromBeforeALiftPausesNoMore(t *testing.T) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	a := assistants.NewAnswers(t, chat.WithClock(func() time.Time { return now }))
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	refused := now.Add(time.Minute)
	pause := func(at time.Time, r chat.PauseReason) chat.ObservePause {
		t.Helper()
		p := chat.ObservePause{Until: at.Add(30 * 24 * time.Hour), Reason: r, RefusedAt: at}
		if err := a.Observing.PauseObserving(a.As(a.Bot), a.General, p, []uuid.UUID{uuid.NewV7()}); err != nil {
			t.Fatal(err)
		}
		c, _ := a.Service.Channel(a.Bob, a.General)
		return c.ObservePause
	}
	if p := pause(now.Add(30*time.Second), chat.PauseSpendingLimit); !p.Paused(now) {
		t.Fatalf("not paused: %+v", p)
	}
	now = now.Add(2 * time.Minute) // the limit is raised after the refusal
	if err := a.Observing.LiftBillingPauses(a.Ada, a.General, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	a.Store.Notices()
	if p := pause(refused, chat.PauseSpendingLimit); p.Paused(now) || len(pausedRequests(a)) != 0 {
		t.Errorf("a stale refusal paused %+v", p)
	}
	if p := pause(now.Add(time.Second), chat.PauseSpendingLimit); !p.Paused(now) || p.Reason != chat.PauseSpendingLimit {
		t.Errorf("a refusal after the lift did not pause: %+v", p)
	}
	// Resume now is a lift too; a cap pauses still.
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	if p := pause(refused, chat.PauseBilling); p.Paused(now) {
		t.Errorf("a refusal from before Resume now paused %+v", p)
	}
	if p := pause(refused, chat.PauseCap); !p.Paused(now) || p.Reason != chat.PauseCap {
		t.Errorf("a cap did not pause: %+v", p)
	}
}
