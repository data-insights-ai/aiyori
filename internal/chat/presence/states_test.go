// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestABrowserWatchesAtMost200People(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	ids := make([]uuid.UUID, presence.MaxWatched+1)
	for i := range ids {
		ids[i] = uuid.NewV7()
	}
	if _, err := h.service.Watch(ada, "tab-1", ids); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("201 people: %v, want ErrInvalidInput", err)
	}
	if _, err := h.service.ListPresence(ada, ids); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("listing 201 people: %v, want ErrInvalidInput", err)
	}
	// The same person twice counts once.
	if _, err := h.service.Watch(ada, "tab-1", append(ids[:presence.MaxWatched], ids[0])); err != nil {
		t.Errorf("200 people and one again: %v", err)
	}
	if _, err := h.service.Watch(ada, "", ids[:1]); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("no connection: %v", err)
	}
	if len(h.states.watches) != 1 || len(h.states.watches[0].People) != presence.MaxWatched {
		t.Errorf("watch lists handed on: %+v", h.states.watches)
	}
}

func TestAWatchListGrantsPresenceToCoMembersAndNothingBeyondToAGuest(t *testing.T) {
	h := newHarness(t, presence.WithDoNotDisturb(away{}))
	ada, adaID := h.Member()
	_, bobID := h.Member()
	_, carlaID := h.Member()
	if _, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID}); err != nil {
		t.Fatal(err)
	}
	views, err := h.service.Watch(ada, "tab-1", []uuid.UUID{carlaID, bobID, adaID})
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 3 || len(h.states.watches) != 1 {
		t.Fatalf("views %+v, watches %+v", views, h.states.watches)
	}
	w := h.states.watches[0]
	if w.Connection != "tab-1" || w.Viewer != adaID {
		t.Errorf("watch %+v", w)
	}
	grants := map[uuid.UUID]presence.Grant{}
	for _, g := range w.People {
		grants[g.UserID] = g
	}
	if !grants[adaID].Presence || !grants[bobID].Presence || grants[carlaID].Presence || !grants[carlaID].DoNotDisturb {
		t.Errorf("ada's grants %+v: presence of herself and bob, carla's status and do not disturb", grants)
	}

	// A guest who shares a conversation with ada alone is told of her
	// only, and of nobody's do not disturb.
	guest := identity.WithPrincipal(t.Context(), identity.Principal{UserID: carlaID, Role: identity.RoleGuest})
	if _, err := h.Channels.OpenDirect(ada, []uuid.UUID{carlaID}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Watch(guest, "guest-tab", []uuid.UUID{adaID, bobID}); err != nil {
		t.Fatal(err)
	}
	if got := h.states.watches[1].People; len(got) != 1 || got[0] != (presence.Grant{UserID: adaID, Presence: true}) {
		t.Errorf("the guest's grants %+v", got)
	}
}

func TestAStateCarriesPresenceStatusAndDoNotDisturb(t *testing.T) {
	dnd := away{}
	h := newHarness(t, presence.WithDoNotDisturb(dnd))
	ada, adaID := h.Member()
	h.connected(presence.Connection{UserID: adaID, ID: "tab"})
	if _, err := h.service.SetStatus(ada, presence.NewStatus{Emoji: "🎧", Text: "Focus"}); err != nil {
		t.Fatal(err)
	}
	dnd[adaID] = true
	h.flush()
	// The relay queues status and do not disturb changes (Changed).
	h.service.Changed(adaID)
	h.flush()
	if len(h.states.batches) != 2 {
		t.Fatalf("batches %+v", h.states.batches)
	}
	st := h.states.batches[1][0]
	if st.UserID != adaID || st.Presence != presence.Online || st.Status == nil || st.Status.Text != "Focus" || !st.DoNotDisturb {
		t.Errorf("state %+v", st)
	}
}

func TestALargeConversationShowsNobodyTyping(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "all-hands", chat.KindPublic)
	for range chat.LargeFrom - 1 {
		member, _ := h.Member()
		if _, err := h.Channels.Join(member, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if large, err := h.Store.Large(t.Context(), c.ID); err != nil || !large {
		t.Fatalf("a conversation of %d is large: %t, %v", chat.LargeFrom, large, err)
	}
	h.Live.Events()
	if err := h.service.Typing(ada, c.ID, uuid.UUID{}); err != nil {
		t.Fatalf("typing in a large conversation: %v, want it to succeed", err)
	}
	if got := h.Live.Events(); slices.ContainsFunc(got, func(e chat.Event) bool { return e.Type == chat.TypingStarted }) {
		t.Errorf("typing published in a large conversation: %+v", got)
	}
}

// A key limited to channels shares only those with the people it asks
// about (ADR 0009): the people of the account's other conversations show
// their status and do not disturb, open to everyone, but no presence. An
// unlimited caller of the same account sees as before.
func TestAKeyLimitedToChannelsSeesPresenceOnlyOfTheirPeople(t *testing.T) {
	h := newHarness(t, presence.WithDoNotDisturb(away{}))
	ada, _ := h.Member()
	_, bobID := h.Member()
	_, carlaID := h.Member()
	withBob, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.OpenDirect(ada, []uuid.UUID{carlaID}); err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(ada)
	p.Channels = []uuid.UUID{withBob.ID}
	key := identity.WithPrincipal(t.Context(), p)
	watched := func(as context.Context) presence.Watch {
		t.Helper()
		if _, err := h.service.Watch(as, "tab", []uuid.UUID{bobID, carlaID}); err != nil {
			t.Fatal(err)
		}
		return h.states.watches[len(h.states.watches)-1]
	}

	w := watched(key)
	grants := map[uuid.UUID]presence.Grant{}
	for _, g := range w.People {
		grants[g.UserID] = g
	}
	if !grants[bobID].Presence || grants[carlaID].Presence || !grants[carlaID].DoNotDisturb {
		t.Errorf("the limited key's grants %+v: bob's presence, carla's do not disturb only", grants)
	}
	if !w.Reach.Limited || !slices.Equal(w.Reach.Channels, []uuid.UUID{withBob.ID}) {
		t.Errorf("the watch names the key's reach as %+v", w.Reach)
	}

	w = watched(ada)
	for _, g := range w.People {
		if !g.Presence {
			t.Errorf("the account's own session lost the presence of %v", g.UserID)
		}
	}
	if w.Reach.Limited {
		t.Errorf("a session's watch is limited to %+v", w.Reach)
	}
}

// A call that presents an invocation's read handle reads no more than its
// grant (identity.Principal.ReadsPublic): of people it shares no
// conversation with it sees nothing, as a guest. The agent's key without
// the handle sees their status and do not disturb as before.
func TestAHandleSeesNothingOfPeopleItSharesNoConversationWith(t *testing.T) {
	h := newHarness(t, presence.WithDoNotDisturb(away{}))
	_, carlaID := h.Member()
	agent := uuid.NewV7()
	h.Accounts[agent] = true
	key := identity.Principal{UserID: agent, Role: identity.RoleMember, KeyID: uuid.NewV7()}
	views, err := h.service.ListPresence(identity.WithPrincipal(t.Context(), key), []uuid.UUID{carlaID})
	if err != nil || len(views) != 1 {
		t.Fatalf("the key alone sees %+v, %v", views, err)
	}
	key.Invocation = "handle"
	views, err = h.service.ListPresence(identity.WithPrincipal(t.Context(), key), []uuid.UUID{carlaID})
	if err != nil || len(views) != 0 {
		t.Errorf("with the handle it sees %+v, %v", views, err)
	}
}
