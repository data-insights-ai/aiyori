// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A guest finds nothing in a public channel it is not in (docs/explanation/guests.md).
func TestAGuestsSearchFindsNoPublicChannel(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Person(identity.RoleAdmin)
	gus, gusID := h.Person(identity.RoleGuest)
	general := h.Channel(ada, "general", chat.KindPublic)
	project := h.Channel(ada, "project", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, project.ID, gusID); err != nil {
		t.Fatal(err)
	}
	h.Post(ada, general.ID, "the launch is public")
	mine := h.Post(ada, project.ID, "the launch is ours")
	for _, q := range []string{"launch", "in:#general", "in:#general launch"} {
		got := h.search(gus, q)
		if slices.ContainsFunc(got.Channels, func(c chat.ChannelView) bool { return c.ID == general.ID }) {
			t.Errorf("%q found #general: %+v", q, got)
		}
	}
	if got := idsOf(h.search(gus, "launch")); !slices.Equal(got, []uuid.UUID{mine.ID}) {
		t.Errorf("its own channel: %v", got)
	}
	h.embedAll()
	if got := h.ask(gus, "launch", uuid.UUID{}); slices.ContainsFunc(got, func(id uuid.UUID) bool { return id != mine.ID }) {
		t.Errorf("the guest's workspace search found %v", got)
	}
}

// An answer in a conversation with a guest cites no public channel the
// guest does not read. In private #project it may cite what all its
// members read; in public #lobby, which Bob reads without being in it, it
// cites no private channel, not even #project, where everyone in #lobby is.
func TestAnAnswerBesideAGuestCitesNoPublicChannelItDoesNotRead(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Person(identity.RoleAdmin)
	bob, _ := h.Person(identity.RoleMember)
	_, gusID := h.Person(identity.RoleGuest)
	general := h.Channel(ada, "general", chat.KindPublic)
	lobby := h.Channel(ada, "lobby", chat.KindPublic)
	project := h.Channel(ada, "project", chat.KindPrivate)
	for _, c := range []uuid.UUID{lobby.ID, project.ID} {
		if _, err := h.Channels.AddMember(ada, c, gusID); err != nil {
			t.Fatal(err)
		}
	}
	elsewhere := h.Post(ada, general.ID, "launch on Tuesday")
	here := h.Post(ada, lobby.ID, "launch notes in the lobby")
	shared := h.Post(ada, project.ID, "launch checklist")
	h.embedAll()
	all := []uuid.UUID{elsewhere.ID, here.ID, shared.ID}
	got := h.ask(ada, "launch", project.ID)
	if slices.Contains(got, elsewhere.ID) || !slices.Contains(got, shared.ID) || !slices.Contains(got, here.ID) {
		t.Errorf("within #project found %v", got)
	}
	if ids, err := h.service.Citable(ada, project.ID, all); err != nil || len(ids) != 2 || !slices.Contains(ids, here.ID) || !slices.Contains(ids, shared.ID) {
		t.Errorf("citable within #project: %v, %v", ids, err)
	}
	// Whoever asks in #lobby, a member or Bob, who is not in it.
	for _, asker := range []context.Context{ada, bob} {
		if got := h.ask(asker, "launch", lobby.ID); !slices.Equal(got, []uuid.UUID{here.ID}) {
			t.Errorf("within #lobby found %v; want only #lobby's own", got)
		}
		if ids, err := h.service.Citable(asker, lobby.ID, all); err != nil || !slices.Equal(ids, []uuid.UUID{here.ID}) {
			t.Errorf("citable within #lobby: %v, %v", ids, err)
		}
	}
}
