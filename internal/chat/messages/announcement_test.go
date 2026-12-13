// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// join adds a new member to c as its owner and returns them.
func join(t *testing.T, h *chattest.Stack, owner context.Context, c chat.ChannelView, role identity.Role) (context.Context, uuid.UUID) {
	t.Helper()
	ctx, id := h.Person(role)
	if _, err := h.Channels.AddMember(owner, c.ID, id); err != nil {
		t.Fatal(err)
	}
	return ctx, id
}

// In an announcement channel its owners, admins and posters post; a
// reader's post, also-in-channel reply, quote into it and check before a
// draft or a scheduled message are refused, with the reason.
func TestOnlyPostersPostInAnAnnouncementChannel(t *testing.T) {
	h := chattest.NewStack(t)
	owner, reader, c := h.Announced(chat.DefaultPosting())
	poster, posterID := join(t, h, owner, c, identity.RoleMember)
	if _, err := h.Channels.SetPosters(owner, c.ID, []chat.Poster{{Kind: chat.PosterAccount, ID: posterID}}); err != nil {
		t.Fatal(err)
	}
	admin, _ := join(t, h, owner, c, identity.RoleAdmin)
	news := h.Post(owner, c.ID, "We ship on Monday.")
	h.Post(poster, c.ID, "Release notes are up.")
	h.Post(admin, c.ID, "Maintenance tonight.")
	// An API key posts as its account.
	h.Post(identity.WithPrincipal(t.Context(), identity.Principal{UserID: posterID, Role: identity.RoleMember, KeyID: uuid.NewV7()}), c.ID, "From the pipeline.")

	refused := map[string]error{}
	_, refused["post"] = h.Messages.Post(reader, c.ID, chat.NewMessage{Markdown: "Me too"})
	_, refused["also in channel"] = h.Messages.Post(reader, c.ID, chat.NewMessage{Markdown: "Me too", ThreadRootID: news.ID, AlsoInChannel: true})
	_, refused["quote"] = h.Messages.Quote(reader, news.ID, messages.QuoteRequest{ChannelID: c.ID, Markdown: "Noted"})
	refused["draft or schedule"] = h.Messages.CanPost(reader, c.ID, chat.NewMessage{})
	readerKey := identity.WithPrincipal(t.Context(), identity.Principal{UserID: mustID(t, reader), Role: identity.RoleMember, KeyID: uuid.NewV7()})
	_, refused["the reader's key"] = h.Messages.Post(readerKey, c.ID, chat.NewMessage{Markdown: "via key"})
	for path, err := range refused {
		if !errors.Is(err, chat.ErrNotPoster) || !errors.Is(err, chat.ErrForbidden) {
			t.Errorf("%s: %v", path, err)
		}
	}
	// A reply that stays in its thread is a reader's while readers reply.
	if _, err := h.Messages.Post(reader, c.ID, chat.NewMessage{Markdown: "When exactly?", ThreadRootID: news.ID}); err != nil {
		t.Errorf("reply: %v", err)
	}
	if err := h.Messages.CanPost(reader, c.ID, chat.NewMessage{ThreadRootID: news.ID}); err != nil {
		t.Errorf("draft of a reply: %v", err)
	}
	if v, err := h.Service.Channel(reader, c.ID); err != nil || v.MayPost || v.NotifyAll {
		t.Errorf("the reader's view: %+v, %v", v, err)
	}
	if v, err := h.Service.Channel(poster, c.ID); err != nil || !v.MayPost || !v.NotifyAll {
		t.Errorf("the poster's view: %+v, %v", v, err)
	}
}

// mustID is the account of ctx.
func mustID(t *testing.T, ctx context.Context) uuid.UUID {
	t.Helper()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return p.UserID
}

// A group names its people as posters, a synced one too; a guest in it
// posts only when named itself.
func TestAGroupsPeoplePostAndAGuestOnlyByName(t *testing.T) {
	h := chattest.NewStack(t)
	groupID := uuid.NewV7()
	groups := chattest.Groups{groupID: nil}
	h.Service.SetGroups(groups)
	owner, _, c := h.Announced(chat.Posting{})
	if _, err := h.Channels.SetPosters(owner, c.ID, []chat.Poster{{Kind: chat.PosterGroup, ID: groupID}}); err != nil {
		t.Fatal(err)
	}
	hr, hrID := join(t, h, owner, c, identity.RoleMember)
	guest, guestID := h.Person(identity.RoleGuest)
	admin, _ := join(t, h, owner, c, identity.RoleAdmin) // only an admin adds a guest
	if _, err := h.Channels.AddMember(admin, c.ID, guestID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Messages.Post(hr, c.ID, chat.NewMessage{Markdown: "Payroll"}); !errors.Is(err, chat.ErrNotPoster) {
		t.Fatalf("before joining the group: %v", err)
	}
	groups[groupID] = []uuid.UUID{hrID, guestID}
	h.Post(hr, c.ID, "Payroll runs on the 25th.")
	if _, err := h.Messages.Post(guest, c.ID, chat.NewMessage{Markdown: "Hello"}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a guest through the group: %v", err)
	}
	if _, err := h.Channels.SetPosters(owner, c.ID, []chat.Poster{{Kind: chat.PosterGroup, ID: groupID}, {Kind: chat.PosterAccount, ID: guestID}}); err != nil {
		t.Fatal(err)
	}
	h.Post(guest, c.ID, "Hello from outside.")
}

// Readers reply only while readerReplies allows; an edit needs the right
// to say it now, so a poster taken off the list edits no more; it
// still forgets or deletes what it said.
func TestReadersReplyAsAllowedAndEditsFollowTheList(t *testing.T) {
	h := chattest.NewStack(t)
	owner, _, c := h.Announced(chat.Posting{})
	poster, posterID := join(t, h, owner, c, identity.RoleMember)
	reader, _ := join(t, h, owner, c, identity.RoleMember)
	if _, err := h.Channels.SetPosters(owner, c.ID, []chat.Poster{{Kind: chat.PosterAccount, ID: posterID}}); err != nil {
		t.Fatal(err)
	}
	news := h.Post(poster, c.ID, "Office closed Friday.")
	if _, err := h.Messages.Post(reader, c.ID, chat.NewMessage{Markdown: "Why?", ThreadRootID: news.ID}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reply while readers do not reply: %v", err)
	}
	if err := h.Messages.CanPost(reader, c.ID, chat.NewMessage{ThreadRootID: news.ID}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a scheduled reply: %v", err)
	}
	if _, err := h.Channels.SetPosters(owner, c.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Messages.Edit(poster, news.ID, new("Office closed Thursday.")); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("an edit off the list: %v", err)
	}
	if err := h.Messages.Delete(poster, news.ID); err != nil {
		t.Errorf("deleting one's own stays open: %v", err)
	}
}

// A sealed message in an encrypted announcement channel follows the same
// rule: the server reads no text, but who posts is no secret.
func TestASealedPostFollowsThePostingMode(t *testing.T) {
	h, ada, bob, c := encrypted(t)
	if _, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	sealed := chat.NewMessage{Sealed: &chat.Sealed{Ciphertext: sealedText, Epoch: 3}}
	if _, err := h.Messages.Post(bob, c.ID, sealed); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader's ciphertext: %v", err)
	}
	if _, err := h.Messages.Post(ada, c.ID, sealed); err != nil {
		t.Errorf("the owner's: %v", err)
	}
}
