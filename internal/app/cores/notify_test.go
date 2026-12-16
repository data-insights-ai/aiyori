// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package cores

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

func TestConversationsAnswerForChat(t *testing.T) {
	t.Parallel()
	store := chattest.NewStore()
	chats := chat.NewService(store, chattest.Accounts{}, membackend.New())
	rooms := channels.New(chats, store)
	posts := messages.New(chats, store)
	ada := uuid.NewV7()
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(ctx, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	m, err := posts.Post(ctx, c.ID, chat.NewMessage{Markdown: "deploy now"})
	if err != nil {
		t.Fatal(err)
	}
	bob, gone := uuid.NewV7(), uuid.NewV7()
	talk := Conversations{Chats: chats, Channels: rooms, Accounts: enabled{ada: true, gone: false}}
	if ids, err := talk.Members(t.Context(), c.ID); err != nil || len(ids) != 1 || ids[0] != ada {
		t.Errorf("Members = %v, %v", ids, err)
	}
	if text, ok, err := talk.Text(t.Context(), c.ID, m.ID); err != nil || !ok || text != "deploy now" {
		t.Errorf("Text = %q %v %v", text, ok, err)
	}
	if err := talk.Readable(t.Context(), uuid.NewV7(), uuid.NewV7()); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("Readable of nothing = %v, want notify's not found", err)
	}
	if unread, err := talk.Unread(ctx); err != nil || len(unread) != 0 {
		t.Errorf("Unread = %+v, %v; nobody else wrote", unread, err)
	}
	// Bob reads the public channel but is no member; the other account is disabled.
	if got, err := talk.Reachable(t.Context(), c.ID, []uuid.UUID{ada, bob, gone}); err != nil || len(got) != 1 || got[0] != ada {
		t.Errorf("Reachable in the channel = %v, %v; want ada alone", got, err)
	}
	if got, err := talk.Reachable(t.Context(), uuid.UUID{}, []uuid.UUID{ada, gone}); err != nil || len(got) != 1 {
		t.Errorf("Reachable without a channel = %v, %v; want the enabled one", got, err)
	}
	if got, err := talk.Reachable(t.Context(), uuid.NewV7(), []uuid.UUID{ada}); err != nil || len(got) != 0 {
		t.Errorf("Reachable in a conversation that is gone = %v, %v", got, err)
	}
}

// enabled answers identity's PeopleOf from a map: true is an enabled
// person, false disabled or no person, absent unknown.
type enabled map[uuid.UUID]bool

func (e enabled) PeopleOf(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !e[id] }), nil
}

// Kinds answers identity's Kinds: the ids in the map whose value is false
// are assistants here, the others people.
func (e enabled) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out := map[uuid.UUID]identity.Kind{}
	for _, id := range ids {
		if v, ok := e[id]; ok && !v {
			out[id] = identity.KindAssistant
		} else {
			out[id] = identity.KindPerson
		}
	}
	return out, nil
}

// Guests answers identity's Guests: the zero UUID's entry names none, so a
// test marks a guest through guests.
func (enabled) Guests(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	g, _ := ctx.Value(guestKey{}).(uuid.UUID)
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return id != g }), nil
}

type guestKey struct{}

// The reactions notify's entry is made of name each reactor once with
// whether an assistant gave it, and a guest learns only of the members of
// the conversation.
func TestConversationsTellTheReactionsAsTheViewerMaySeeThem(t *testing.T) {
	t.Parallel()
	store := chattest.NewStore()
	chats := chat.NewService(store, chattest.Accounts{}, membackend.New())
	rooms := channels.New(chats, store)
	posts := messages.New(chats, store)
	ada, bot, left := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(ctx, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	m, err := posts.Post(ctx, c.ID, chat.NewMessage{Markdown: "shipped"})
	if err != nil {
		t.Fatal(err)
	}
	err = store.InTx(t.Context(), func(ctx context.Context, tx chat.Store) error {
		for _, r := range []chat.Reaction{{UserID: bot, Emoji: "👀"}, {UserID: left, Emoji: "🎉"}, {UserID: ada, Emoji: "👍"}} {
			r.MessageID = m.ID
			if _, err := tx.InsertReaction(ctx, r); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	talk := Conversations{Chats: chats, Channels: rooms, Accounts: enabled{ada: true, bot: false}}
	in := []notify.MessageIn{{ChannelID: c.ID, MessageID: m.ID}}

	got, err := talk.Reactions(t.Context(), ada, in)
	if err != nil || len(got[m.ID]) != 3 {
		t.Fatalf("a member: %+v, %v; want all three", got, err)
	}
	for _, r := range got[m.ID] {
		if r.Assistant != (r.UserID == bot) {
			t.Errorf("%+v: only the assistant's is an assistant's", r)
		}
	}
	guest := uuid.NewV7()
	got, err = talk.Reactions(context.WithValue(t.Context(), guestKey{}, guest), guest, in)
	if err != nil || len(got[m.ID]) != 1 || got[m.ID][0].UserID != ada {
		t.Errorf("a guest: %+v, %v; want ada's alone, the only member", got, err)
	}
}
