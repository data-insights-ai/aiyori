// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Chat asks identity before it adds a member: someone else's assistant
// is refused, the owner's and an admin's request goes through.
func TestOnlyTheOwnerOrAnAdminAddsAPersonsAssistantToAChannel(t *testing.T) {
	h := newHarness(t)
	store := chattest.NewStore()
	core := chat.NewService(store, h.identities, membackend.New())
	chats := channels.New(core, store)
	admin := h.admin()
	bob, _ := h.member()
	carla, _ := h.member()
	mine := h.create(bob, assistant.OwnerMe, "Bob's helper")
	org := h.create(admin, assistant.OwnerOrganization, "Release Helper")

	room, err := chats.CreateChannel(carla, channels.NewChannel{Name: "carlas-room", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := chats.AddMember(carla, room.ID, mine.ID); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("carla added Bob's assistant: %v", err)
	}
	if _, err := chats.OpenDirect(carla, []uuid.UUID{mine.ID}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("carla opened a direct conversation with Bob's assistant: %v", err)
	}
	if _, err := chats.AddMember(carla, room.ID, org.ID); err != nil {
		t.Errorf("carla adds the organization's assistant: %v", err)
	}
	if _, err := chats.Join(bob, room.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := chats.AddMember(bob, room.ID, mine.ID); err != nil {
		t.Errorf("the owner adds it: %v", err)
	}
	// Carla now shares the channel with it: she sees its name, may not
	// add it elsewhere.
	members, err := core.Members(carla, room.ID)
	if err != nil || !slices.ContainsFunc(members, func(m chat.Member) bool { return m.UserID == mine.ID }) {
		t.Errorf("members %+v, %v", members, err)
	}
	directory, _ := h.identities.Directory(carla)
	i := slices.IndexFunc(directory, func(e identity.Person) bool { return e.ID == mine.ID })
	if i < 0 || directory[i].DisplayName != "Bob's helper" || directory[i].Addable {
		t.Errorf("carla's directory %+v", directory)
	}
	other, err := chats.CreateChannel(carla, channels.NewChannel{Name: "carlas-other", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := chats.AddMember(carla, other.ID, mine.ID); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("carla added Bob's assistant after seeing it: %v", err)
	}

	adminRoom, err := chats.CreateChannel(admin, channels.NewChannel{Name: "admins", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := chats.AddMember(admin, adminRoom.ID, mine.ID); err != nil {
		t.Errorf("an admin adds it: %v", err)
	}
}
