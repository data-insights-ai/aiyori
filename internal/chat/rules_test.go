// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestOnlyAdminsCreateChannelsWhenTheWorkspaceSaysSo(t *testing.T) {
	r := chattest.OpenWorkspace(0)
	h := chattest.NewStack(t, chat.WithWorkspace(r))
	r.W.ChannelCreation = identity.WhoAdmins
	bob, _ := h.Member()
	if _, err := h.Channels.CreateChannel(bob, channels.NewChannel{Name: "mine", Kind: chat.KindPublic}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("member creates: %v", err)
	}
	admin, _ := h.Person(identity.RoleAdmin)
	h.Channel(admin, "team", chat.KindPrivate)
	_, otherID := h.Member()
	if _, err := h.Channels.OpenDirect(bob, []uuid.UUID{otherID}); err != nil {
		t.Errorf("direct messages stay open to everyone: %v", err)
	}
}

func TestAuthorsEditAndDeleteWithinTheWindows(t *testing.T) {
	r := chattest.OpenWorkspace(0)
	h := chattest.NewStack(t, chat.WithWorkspace(r))
	r.W.EditWindowMinutes, r.W.DeleteWindowMinutes = 10, 60
	owner, _ := h.Member()
	c := h.Channel(owner, "team", chat.KindPublic)
	ada, _ := h.Member()
	if _, err := h.Channels.Join(ada, c.ID); err != nil {
		t.Fatal(err)
	}
	m := h.Post(ada, c.ID, "hello")
	h.Now = h.Now.Add(9 * time.Minute)
	if _, err := h.Messages.Edit(ada, m.ID, new("hello again")); err != nil {
		t.Errorf("edit within the window: %v", err)
	}
	h.Now = h.Now.Add(2 * time.Minute)
	if _, err := h.Messages.Edit(ada, m.ID, new("too late")); !errors.Is(err, chat.ErrExpired) {
		t.Errorf("edit after the window: %v", err)
	}
	h.Now = h.Now.Add(time.Hour)
	if err := h.Messages.Delete(ada, m.ID); !errors.Is(err, chat.ErrExpired) {
		t.Errorf("delete after the window: %v", err)
	}
	if err := h.Messages.Delete(owner, m.ID); err != nil {
		t.Errorf("owners moderate at any time: %v", err)
	}
}

func TestUploadsFollowTheWorkspaceLimits(t *testing.T) {
	r := chattest.OpenWorkspace(0)
	h := chattest.NewStack(t, chat.WithWorkspace(r))
	r.W.MaxUploadSize, r.W.MaxAttachments = 1<<20, 1
	ada, _ := h.Member()
	c := h.Channel(ada, "team", chat.KindPublic)
	big := strings.Repeat("x", 1<<20+1)
	_, err := h.Files.Upload(ada, c.ID, chat.Upload{Name: "big.txt", Body: strings.NewReader(big)})
	if !errors.Is(err, chat.ErrTooLarge) || !strings.Contains(err.Error(), "1 MiB") {
		t.Errorf("upload above the limit: %v", err)
	}
	one, two := h.Upload(ada, c.ID, "a.txt", "a"), h.Upload(ada, c.ID, "b.txt", "b")
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{AttachmentIDs: []uuid.UUID{one.ID, two.ID}}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("two files where one is allowed: %v", err)
	}
	r.W.MaxUploadSize = chat.MaxAttachmentSize * 2
	_, err = h.Files.Upload(ada, c.ID, chat.Upload{Name: "huge.txt", Body: strings.NewReader(strings.Repeat("x", chat.MaxAttachmentSize+1))})
	if !errors.Is(err, chat.ErrTooLarge) {
		t.Errorf("a workspace never raises the server's bound: %v", err)
	}
}

// A channel's owners are read without a caller, for what other modules
// tell them outside any request; its members are no owners.
func TestOwnerIDsAreReadWithoutACaller(t *testing.T) {
	h := chattest.NewStack(t)
	owner, ownerID := h.Member()
	c := h.Channel(owner, "team", chat.KindPublic)
	_, memberID := h.Member()
	if _, err := h.Channels.AddMember(owner, c.ID, memberID); err != nil {
		t.Fatal(err)
	}
	if got, err := h.Service.OwnerIDs(t.Context(), c.ID); err != nil || len(got) != 1 || got[0] != ownerID {
		t.Errorf("owners %v, %v", got, err)
	}
}
