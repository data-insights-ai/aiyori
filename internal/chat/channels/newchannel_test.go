// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Checking a new channel refuses what creating it would and creates
// nothing, so the channel can still be created.
func TestCheckingANewChannelAnswersAsCreatingItWould(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	h.Channel(ada, "general", chat.KindPublic)
	for name, c := range map[string]struct {
		req  channels.NewChannel
		want error
	}{
		"a taken name": {channels.NewChannel{Name: "General", Kind: chat.KindPrivate}, chat.ErrConflict},
		"no name":      {channels.NewChannel{Name: "two words", Kind: chat.KindPrivate}, chat.ErrInvalidInput},
		"a direct one": {channels.NewChannel{Name: "sales", Kind: chat.KindDirect}, chat.ErrInvalidInput},
		"a long topic": {channels.NewChannel{Name: "sales", Kind: chat.KindPublic, Topic: strings.Repeat("x", 251)}, chat.ErrInvalidInput},
	} {
		_, err := h.Channels.CheckNewChannel(ada, c.req)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	req := channels.NewChannel{Name: "Acme", Kind: chat.KindPrivate, Topic: " The project "}
	c, err := h.Channels.CheckNewChannel(ada, req)
	if err != nil || c.Name != "acme" || c.Topic != "The project" {
		t.Fatalf("checked %+v, %v", c, err)
	}
	if _, err := h.Channels.CreateChannel(ada, req); err != nil {
		t.Errorf("creating it after the check: %v", err)
	}
}

// Who may be added to a channel that does not exist yet is as by hand:
// an enabled account, and a guest by an admin alone.
func TestCheckingNewMembersAnswersAsAddingThemWould(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Person(identity.RoleAdmin)
	bob, bobID := h.Member()
	_, gusID := h.Person(identity.RoleGuest)
	if err := h.Channels.CheckNewMembers(ada, []uuid.UUID{bobID, gusID}, nil); err != nil {
		t.Errorf("an admin: %v", err)
	}
	if err := h.Channels.CheckNewMembers(bob, []uuid.UUID{gusID}, nil); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member adds a guest: %v", err)
	}
	if err := h.Channels.CheckNewMembers(ada, []uuid.UUID{uuid.NewV7()}, nil); err == nil {
		t.Error("an account that does not exist may be added")
	}
}

// A discarded channel is archived and gives its name back.
func TestADiscardedChannelGivesItsNameBack(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	name := strings.Repeat("a", 80)
	c := h.Channel(ada, name, chat.KindPublic)
	if err := h.Channels.DiscardChannel(bob, c.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("another member discards it: %v", err)
	}
	if err := h.Channels.DiscardChannel(ada, c.ID); err != nil {
		t.Fatal(err)
	}
	got, err := h.Service.Channel(ada, c.ID)
	if err != nil || !got.Archived() || got.Name == name || len(got.Name) != 80 {
		t.Errorf("discarded %+v, %v", got.Channel, err)
	}
	h.Channel(ada, name, chat.KindPublic)
}
