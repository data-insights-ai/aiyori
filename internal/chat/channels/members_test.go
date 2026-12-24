// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestMembersAddLeaveAndAreRemoved(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	_, eveID := h.Member()
	c := h.Channel(ada, "team", chat.KindPrivate)
	if _, err := h.Channels.AddMember(bob, c.ID, bobID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider adds themselves to a private channel: %v", err)
	}
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.AddMember(bob, c.ID, eveID); err != nil {
		t.Errorf("a member adds someone: %v", err)
	}
	if _, err := h.Channels.AddMember(ada, c.ID, uuid.NewV7()); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("unknown account: %v", err)
	}
	if err := h.Channels.RemoveMember(bob, c.ID, eveID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member removes another: %v", err)
	}
	if err := h.Channels.RemoveMember(ada, c.ID, eveID); err != nil {
		t.Errorf("the owner removes a member: %v", err)
	}
	if err := h.Channels.RemoveMember(ada, c.ID, adaID); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("the last owner leaves: %v", err)
	}
	if err := h.Channels.RemoveMember(bob, c.ID, bobID); err != nil {
		t.Errorf("a member leaves: %v", err)
	}
	if _, err := h.Service.Channel(bob, c.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("after leaving a private channel: %v", err)
	}
	members, _ := h.Service.Members(ada, c.ID)
	if len(members) != 1 || members[0].UserID != adaID {
		t.Errorf("members: %+v", members)
	}
}

func TestASecondOwnerMayLeave(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	_, bobID := h.Member()
	c := h.Channel(ada, "team", chat.KindPublic)
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	h.Store.SetRole(c.ID, bobID, chat.RoleOwner)
	if err := h.Channels.RemoveMember(ada, c.ID, adaID); err != nil {
		t.Errorf("an owner leaves while another remains: %v", err)
	}
}

type failingAccounts struct{}

func (failingAccounts) Addable(context.Context, []uuid.UUID) error {
	return errors.New("identity down")
}

func (failingAccounts) Directable(context.Context, []uuid.UUID) error {
	return errors.New("identity down")
}

func (failingAccounts) ServiceAccountsOf(context.Context, []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	return nil, errors.New("identity down")
}

func (failingAccounts) ServiceAccountOwner(context.Context, uuid.UUID) (uuid.UUID, error) {
	return uuid.UUID{}, errors.New("identity down")
}

func (failingAccounts) Kinds(context.Context, []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	return nil, errors.New("identity down")
}

func (failingAccounts) Parties(context.Context, []uuid.UUID) (map[uuid.UUID]identity.Party, error) {
	return nil, errors.New("identity down")
}

func (failingAccounts) Guests(context.Context, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, errors.New("identity down")
}

func (failingAccounts) ActiveOf(context.Context, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, errors.New("identity down")
}

func TestAFailingAccountCheckIsNoInputError(t *testing.T) {
	store := chattest.NewStore()
	service := channels.New(chat.NewService(store, failingAccounts{}, membackend.New()), store)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	_, err := service.OpenDirect(ctx, []uuid.UUID{uuid.NewV7()})
	if err == nil || errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an infrastructure failure became %v", err)
	}
}

func (failingAccounts) MembersAt(context.Context, []time.Time) ([]int, error) {
	return nil, errors.New("identity down")
}

func (failingAccounts) Manages(context.Context, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, errors.New("identity down")
}

func TestAnAssistantIsAMemberWhoseMessagesCarryItsKind(t *testing.T) {
	ada, bot := uuid.NewV7(), uuid.NewV7()
	accounts := assistants.AssistantAccounts{Accounts: chattest.Accounts{ada: true, bot: true}, Assistants: map[uuid.UUID]bool{bot: true}}
	store := chattest.NewStore()
	service := chat.NewService(store, accounts, membackend.New())
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	c, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "private-with-bot", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.AddMember(as(ada), c.ID, bot); err != nil {
		t.Fatalf("add the assistant: %v", err)
	}
	posted, err := posts.Post(as(bot), c.ID, chat.NewMessage{Markdown: "Hello, I am the assistant."})
	if err != nil || posted.AuthorKind != identity.KindAssistant {
		t.Fatalf("posted %+v, %v", posted, err)
	}
	if _, err := posts.Post(as(ada), c.ID, chat.NewMessage{Markdown: "Hi"}); err != nil {
		t.Fatal(err)
	}
	page, err := history.New(service, store).Messages(as(ada), c.ID, uuid.UUID{}, 10)
	// Below them, the line that Ada added the assistant.
	if err != nil || len(page.Items) != 3 || page.Items[0].AuthorKind != identity.KindPerson || page.Items[1].AuthorKind != identity.KindAssistant ||
		page.Items[2].System == nil || page.Items[2].System.Kind != chat.SystemAdded || page.Items[2].System.UserID != bot {
		t.Errorf("listed %+v, %v", page.Items, err)
	}
}

// A disabled or enabled account's direct partners hear channels.changed on
// their own topics, and nobody else.
func TestTheDirectPartnersOfAnAccountAreTold(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	_, bobID := h.Member()
	_, carlaID := h.Member()
	direct, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	group, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID, carlaID})
	if err != nil {
		t.Fatal(err)
	}
	h.Channel(ada, "plans", chat.KindPublic)
	h.Store.Events()
	if err := h.Channels.TellDirectPartners(t.Context(), bobID); err != nil {
		t.Fatal(err)
	}
	got := chattest.Topics(h.Store.Events())
	slices.Sort(got)
	want := []string{"channels.changed " + chat.UserTopic(adaID), "channels.changed " + chat.UserTopic(adaID), "channels.changed " + chat.UserTopic(carlaID)}
	if !slices.Equal(got, want) {
		t.Errorf("told %v, want %v (conversations %s, %s)", got, want, direct.ID, group.ID)
	}
}

// Only a member brings someone into an encrypted channel: neither an
// admin from outside it, nor a group, a group link or an invitation.
func TestOnlyMembersAddToAnEncryptedChannel(t *testing.T) {
	h := newHarness(t)
	admin, adminID := h.Person(identity.RoleAdmin)
	bob, _ := h.Member()
	_, carolID := h.Member()
	_, gusID := h.Person(identity.RoleGuest)
	vault := h.Channel(bob, "vault", chat.KindPrivate)
	h.Store.SetEncrypted(vault.ID)
	if _, err := h.Channels.AddMember(admin, vault.ID, adminID); !refused(err) {
		t.Errorf("an admin adds themself: %v", err)
	}
	if _, err := h.Channels.AddMember(admin, vault.ID, carolID); !refused(err) {
		t.Errorf("an admin adds someone: %v", err)
	}
	if _, err := h.Channels.AddGroup(admin, vault.ID, uuid.New()); !refused(err) {
		t.Errorf("an admin adds a group: %v", err)
	}
	if err := h.Service.Invitable(t.Context(), adminID, vault.ID); !refused(err) {
		t.Errorf("invitable: %v", err)
	}
	if err := h.Channels.AdmitGuest(t.Context(), gusID, []uuid.UUID{vault.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.Member(t.Context(), vault.ID, gusID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a guest joined by invitation: %v", err)
	}
	if _, err := h.Channels.AddMember(bob, vault.ID, carolID); err != nil {
		t.Errorf("a member adds someone: %v", err)
	}
}

// refused is the answer to someone outside a private channel: it is not
// there for them, or they may not.
func refused(err error) bool {
	return chat.Unreadable(err)
}

// A join, an add or an invitation checks the channel again in its
// transaction: a channel made private or archived, or a caller removed,
// after the checks before it lets nobody in.
func TestJoiningSeesAChangeThatCommittedMeanwhile(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	_, eveID := h.Member()
	c := h.Channel(ada, "team", chat.KindPublic)
	once := true
	h.Store.OnLock(func(tx chat.Store, id uuid.UUID) {
		if !once {
			return
		}
		once = false
		got, err := tx.ChannelByID(t.Context(), id)
		got.Kind = chat.KindPrivate
		if err != nil || tx.UpdateChannel(t.Context(), got) != nil {
			t.Error("make the channel private")
		}
	})
	if _, err := h.Channels.Join(bob, c.ID); err == nil {
		t.Error("joined a channel made private meanwhile")
	}
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	h.RemoveOnWrite(c.ID, bobID)
	if _, err := h.Channels.AddMember(bob, c.ID, eveID); err == nil {
		t.Error("a member removed meanwhile added someone")
	}

	_, gusID := h.Person(identity.RoleGuest)
	once = true
	h.Store.OnLock(func(tx chat.Store, id uuid.UUID) {
		if !once {
			return
		}
		once = false
		got, err := tx.ChannelByID(t.Context(), id)
		got.ArchivedAt = new(time.Now())
		if err != nil || tx.UpdateChannel(t.Context(), got) != nil {
			t.Error("archive the channel")
		}
	})
	if err := h.Channels.AdmitGuest(t.Context(), gusID, []uuid.UUID{c.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.Member(t.Context(), c.ID, gusID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a guest admitted to a channel archived meanwhile: %v", err)
	}
}

// MayAddMember answers as AddMember would, without adding anyone: an
// outsider may not, a member may, one who is in already is reported, and
// an account not yet created is checked by the caller's right alone.
// A member takes back their own add (an applied template's undo, docs/explanation/templates.md) although only owners remove others, and nobody else's: not a
// membership that was there before, nor one someone else added.
func TestAMemberTakesBackTheirOwnAddOnly(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	_, eveID := h.Member()
	c := h.Channel(ada, "team", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	m, added, err := h.Channels.AddNewMember(bob, c.ID, eveID)
	if err != nil || !added || m.AddedBy != bobID {
		t.Fatalf("bob adds eve: %+v %v %v", m, added, err)
	}
	_, again, err := h.Channels.AddNewMember(bob, c.ID, eveID)
	if err != nil || again {
		t.Errorf("eve is in already: %v %v", again, err)
	}
	err = h.Channels.TakeBackAdd(bob, c.ID, eveID, m.JoinedAt)
	if err != nil {
		t.Fatalf("bob takes back his add: %v", err)
	}
	err = h.Channels.TakeBackAdd(bob, c.ID, eveID, m.JoinedAt)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("taken back twice: %v", err)
	}
	byAda, err := h.Channels.AddMember(ada, c.ID, eveID)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Channels.TakeBackAdd(bob, c.ID, eveID, byAda.JoinedAt)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("ada's add taken back by bob: %v", err)
	}
	err = h.Channels.TakeBackAdd(bob, c.ID, adaID, m.JoinedAt)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("the owner, whom bob did not add: %v", err)
	}
	if members, _ := h.Service.Members(ada, c.ID); len(members) != 3 {
		t.Errorf("members %+v", members)
	}
}

// One who left the channel no longer takes back their add: refused, not
// gone, as the membership is still there.
func TestTakingBackAnAddAfterLeavingIsRefused(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	_, eveID := h.Member()
	c := h.Channel(ada, "team", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	m, _, err := h.Channels.AddNewMember(bob, c.ID, eveID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Channels.RemoveMember(bob, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	err = h.Channels.TakeBackAdd(bob, c.ID, eveID, m.JoinedAt)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("after leaving: %v", err)
	}
	err = h.Channels.TakeBackAdd(bob, uuid.NewV7(), eveID, m.JoinedAt)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a channel that is not there: %v", err)
	}
}

func TestMayAddMemberAnswersAsAddingWouldWithoutAdding(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	_, eveID := h.Member()
	c := h.Channel(ada, "team", chat.KindPrivate)
	if _, err := h.Channels.MayAddMember(bob, c.ID, eveID, uuid.UUID{}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider: %v", err)
	}
	already, err := h.Channels.MayAddMember(ada, c.ID, eveID, uuid.UUID{})
	if err != nil || already {
		t.Errorf("a member adds someone: %v %v", already, err)
	}
	if members, _ := h.Service.Members(ada, c.ID); len(members) != 1 {
		t.Errorf("it added someone: %+v", members)
	}
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	already, err = h.Channels.MayAddMember(ada, c.ID, bobID, uuid.UUID{})
	if err != nil || !already {
		t.Errorf("one in already: %v %v", already, err)
	}
	already, err = h.Channels.MayAddMember(ada, c.ID, uuid.UUID{}, uuid.UUID{})
	if err != nil || already {
		t.Errorf("an account not yet created: %v %v", already, err)
	}
	if _, err := h.Channels.MayAddMember(ada, c.ID, uuid.UUID{}, eveID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("an account whose owner is no member: %v", err)
	}
}

// Who joins has not looked at the channel until they mark something read;
// a member from before channels showed their document first is no new one.
func TestANewMembersFirstLook(t *testing.T) {
	for name, tc := range map[string]struct {
		joined time.Time
		first  bool
	}{
		"since then": {time.Date(2027, time.January, 5, 9, 0, 0, 0, time.UTC), true},
		"before":     {time.Date(2026, time.December, 23, 9, 0, 0, 0, time.UTC), false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.Now = tc.joined
			ada, _ := h.Member()
			bob, bobID := h.Member()
			c := h.Channel(ada, "general", chat.KindPublic)
			m := h.Post(ada, c.ID, "hello")
			if v, err := h.Service.Channel(bob, c.ID); err != nil || v.FirstLook {
				t.Errorf("a visitor: %v %v", v.FirstLook, err)
			}
			if v, err := h.Channels.Join(bob, c.ID); err != nil || v.FirstLook != tc.first {
				t.Errorf("joined: %v %v, want %v", v.FirstLook, err, tc.first)
			}
			if v, err := h.Service.Channel(bob, c.ID); err != nil || v.FirstLook != tc.first {
				t.Errorf("opened: %v %v, want %v", v.FirstLook, err, tc.first)
			}
			if err := h.Store.MarkRead(bob, c.ID, bobID, m.ID, h.Now); err != nil {
				t.Fatal(err)
			}
			if v, err := h.Service.Channel(bob, c.ID); err != nil || v.FirstLook {
				t.Errorf("once they read: %v %v", v.FirstLook, err)
			}
		})
	}
}
