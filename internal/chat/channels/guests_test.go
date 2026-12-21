// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A guest reads the channels it is in and no public channel besides
// (docs/explanation/guests.md): not by id, not in the directory, which lists only its
// private channels, and it cannot join one.
func TestAGuestReadsOnlyItsChannels(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Person(identity.RoleAdmin)
	gus, gusID := h.Person(identity.RoleGuest)
	public := h.Channel(ada, "general", chat.KindPublic)
	project := h.Channel(ada, "project", chat.KindPrivate)
	h.Channel(ada, "secret", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, project.ID, gusID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Service.Channel(gus, public.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a public channel by id: %v", err)
	}
	if _, err := h.Service.Channel(gus, project.ID); err != nil {
		t.Errorf("its own channel: %v", err)
	}
	if got, err := h.Channels.Channels(gus, []uuid.UUID{public.ID, project.ID}); err != nil || len(got) != 1 || got[0].ID != project.ID {
		t.Errorf("lookup %+v, %v", got, err)
	}
	for _, typ := range []channels.DirectoryType{channels.TypeAll, channels.TypePublic, channels.TypePrivate} {
		want := 1
		if typ == channels.TypePublic {
			want = 0
		}
		page, err := h.Channels.Directory(gus, channels.DirectoryQuery{Type: typ})
		if err != nil || len(page.Items) != want || want == 1 && page.Items[0].ID != project.ID {
			t.Errorf("directory of %s: %+v, %v; want only its own private channel", typ, page.Items, err)
		}
	}
	if _, err := h.Channels.Join(gus, public.ID); err == nil {
		t.Error("a guest joined a public channel")
	}
	if err := h.Service.Readable(t.Context(), gusID, public.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("realtime of a public channel: %v", err)
	}
	if mine, err := h.Channels.MyChannels(ada, uuid.UUID{}, 50, &gusID); err != nil || len(mine.Items) != 1 || mine.Items[0].ID != project.ID {
		t.Errorf("readable by the guest %+v, %v", mine.Items, err)
	}
}

// Only an admin adds a guest to a further channel; a guest joins no
// default channel but those of its invitation, once, and never a direct
// conversation the invitation names.
func TestOnlyAdminsAddAGuestAndItJoinsItsInvitationsChannels(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person(identity.RoleAdmin)
	bob, bobID := h.Member()
	_, gusID := h.Person(identity.RoleGuest)
	direct, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Service.Invitable(t.Context(), adaID, direct.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a direct conversation is invitable: %v", err)
	}
	general := h.Channel(ada, "general", chat.KindPublic)
	yes := true
	if _, err := h.Channels.UpdateChannel(ada, general.ID, channels.ChannelChange{Default: &yes}); err != nil {
		t.Fatal(err)
	}
	team := h.Channel(bob, "team", chat.KindPrivate)
	if _, err := h.Channels.AddMember(bob, team.ID, gusID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member adds a guest: %v", err)
	}
	if err := h.Channels.JoinDefaults(t.Context(), gusID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.Member(t.Context(), general.ID, gusID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a guest joined a default channel: %v", err)
	}
	for range 2 {
		if err := h.Channels.AdmitGuest(t.Context(), gusID, []uuid.UUID{team.ID, uuid.New(), direct.ID}); err != nil {
			t.Fatalf("admit: %v", err)
		}
	}
	if m, err := h.Store.Member(t.Context(), team.ID, gusID); err != nil || m.Role != chat.RoleMember {
		t.Errorf("not in its invitation's channel: %+v, %v", m, err)
	}
	if _, err := h.Store.Member(t.Context(), direct.ID, gusID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a guest joined a direct conversation: %v", err)
	}
	if err := h.Service.Invitable(t.Context(), bobID, team.ID); err != nil {
		t.Errorf("bob's own private channel: %v", err)
	}
}
