// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A new channel is everyone's; owners make it an announcement channel and
// choose what readers may, which is audited and announced; members and
// direct conversations may not.
func TestOwnersSetThePostingMode(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "news", chat.KindPublic)
	if c.Posting != chat.DefaultPosting() || c.Posting.Mode != chat.PostingEveryone || !c.Posting.ReaderReactions || !c.Posting.ReaderReplies {
		t.Fatalf("a new channel: %+v", c.Posting)
	}
	h.Channels.Join(bob, c.ID) //nolint:errcheck // a member who does not own it
	h.Store.Events()
	v, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement), ReaderReplies: new(false)})
	if err != nil || v.Posting != (chat.Posting{Mode: chat.PostingAnnouncement, ReaderReactions: true, ReaderReplies: false}) {
		t.Fatalf("%+v, %v", v.Posting, err)
	}
	if got := chattest.Topics(h.Store.Events()); !slices.Contains(got, "channel.updated channel:"+c.ID.String()) {
		t.Errorf("events %v", got)
	}
	last := h.Audit.Entries()[len(h.Audit.Entries())-1]
	if last.Action != audit.ChannelUpdated || last.Details["fields"] != "postingMode,readerReplies" ||
		last.Details["postingMode"] != "announcement" || last.Details["readerReplies"] != "false" {
		t.Errorf("audit %+v", last)
	}
	if _, err := h.Channels.UpdateChannel(bob, c.ID, channels.ChannelChange{PostingMode: new(chat.PostingEveryone)}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	if _, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{PostingMode: new(chat.PostingMode("owners"))}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an unknown mode: %v", err)
	}
	_, bobID := h.Member()
	d, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.UpdateChannel(ada, d.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a direct conversation: %v", err)
	}
	if _, err := h.Channels.SetPosters(ada, d.ID, nil); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("posters of a direct conversation: %v", err)
	}
}

// The poster list names accounts and groups that exist, once each, is
// read by whoever reads the channel, and its change is audited with the
// ids and announced; a deleted group leaves it by itself.
func TestThePosterList(t *testing.T) {
	h := newHarness(t)
	groupID := uuid.NewV7()
	h.Service.SetGroups(chattest.Groups{groupID: nil})
	links := grouplinks.New(h.Service, h.Store)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "news", chat.KindPublic)
	account := chat.Poster{Kind: chat.PosterAccount, ID: bobID}
	group := chat.Poster{Kind: chat.PosterGroup, ID: groupID}
	for name, bad := range map[string][]chat.Poster{
		"no group":   {{Kind: chat.PosterGroup, ID: uuid.NewV7()}},
		"a kind":     {{Kind: "team", ID: bobID}},
		"no id":      {{Kind: chat.PosterAccount}},
		"no account": {{Kind: chat.PosterAccount, ID: uuid.NewV7()}},
	} {
		if _, err := h.Channels.SetPosters(ada, c.ID, bad); err == nil {
			t.Errorf("%s: set", name)
		}
	}
	many := make([]chat.Poster, chat.MaxPosters+1)
	for i := range many {
		many[i] = chat.Poster{Kind: chat.PosterAccount, ID: uuid.NewV7()}
	}
	if _, err := h.Channels.SetPosters(ada, c.ID, many); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("too many: %v", err)
	}
	if _, err := h.Channels.SetPosters(bob, c.ID, []chat.Poster{account}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a reader sets it: %v", err)
	}
	h.Store.Events()
	got, err := h.Channels.SetPosters(ada, c.ID, []chat.Poster{account, group, account})
	if err != nil || !slices.Equal(got, []chat.Poster{account, group}) {
		t.Fatalf("%+v, %v", got, err)
	}
	if read, err := h.Service.Posters(bob, c.ID); err != nil || !slices.Equal(read, got) {
		t.Errorf("read: %+v, %v", read, err)
	}
	if evs := h.Store.Events(); !slices.Equal(chattest.Topics(evs), []string{"channel.updated channel:" + c.ID.String()}) || evs[0].Seq == 0 {
		t.Errorf("events %+v, want one at the channel's next position", evs)
	}
	last := h.Audit.Entries()[len(h.Audit.Entries())-1]
	if last.Action != audit.ChannelPostersChanged ||
		last.Details["added"] != "account:"+bobID.String()+",group:"+groupID.String() || last.Details["count"] != "2" {
		t.Errorf("audit %+v", last)
	}
	if err := links.Forget(t.Context(), groupID); err != nil {
		t.Fatal(err)
	}
	if read, _ := h.Service.Posters(ada, c.ID); !slices.Equal(read, []chat.Poster{account}) {
		t.Errorf("after the group was deleted: %+v", read)
	}
	if ev := chattest.Topics(h.Store.Events()); !slices.Contains(ev, "channel.updated channel:"+c.ID.String()) {
		t.Errorf("events after the deletion %v", ev)
	}
}

// Only who a change adds is checked: a poster disabled since, or another
// owner's personal assistant an admin named, stays on the list while an
// owner adds or removes someone else.
func TestAPosterNamedBeforeDoesNotBlockAChange(t *testing.T) {
	ada, admin, bob, carla, gone, bot := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	accounts := assistants.AssistantAccounts{
		Accounts:   chattest.Accounts{ada: true, admin: true, bob: true, carla: true, gone: true, bot: true},
		Assistants: map[uuid.UUID]bool{bot: true},
		Owners:     map[uuid.UUID]uuid.UUID{bot: carla},
	}
	store := chattest.NewStore()
	rooms := channels.New(chat.NewService(store, accounts, membackend.New()), store)
	as := func(id uuid.UUID, role identity.Role) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role})
	}
	c, err := rooms.CreateChannel(as(ada, identity.RoleMember), channels.NewChannel{Name: "news", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	poster := func(id uuid.UUID) chat.Poster { return chat.Poster{Kind: chat.PosterAccount, ID: id} }
	if _, err := rooms.SetPosters(as(admin, identity.RoleAdmin), c.ID, []chat.Poster{poster(gone), poster(bot)}); err != nil {
		t.Fatal(err)
	}
	accounts.Accounts[gone] = false
	got, err := rooms.SetPosters(as(ada, identity.RoleMember), c.ID, []chat.Poster{poster(gone), poster(bot), poster(bob)})
	if err != nil || len(got) != 3 {
		t.Fatalf("adding beside them: %+v, %v", got, err)
	}
	if _, err := rooms.SetPosters(as(ada, identity.RoleMember), c.ID, []chat.Poster{poster(gone), poster(bot)}); err != nil {
		t.Errorf("removing beside them: %v", err)
	}
	_, err = rooms.SetPosters(as(ada, identity.RoleMember), c.ID, []chat.Poster{poster(gone), poster(bot), poster(uuid.NewV7())})
	if !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a new unknown one is still refused: %v", err)
	}
}
