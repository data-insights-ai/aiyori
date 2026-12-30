// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Retention removes a thread by its first message, replies with it however
// new, keeps what is newer, and its quotes without their link, and keeps
// what a legal hold covers.
func TestExpiringMessagesGoesByTheThreadsFirstMessage(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	held := h.Channel(ada, "held", chat.KindPublic)
	old := h.Post(ada, general.ID, "old")
	keptHeld := h.Post(ada, held.ID, "held")
	h.Now = h.Now.Add(30 * 24 * time.Hour)
	reply := h.Reply(ada, old, "a newer reply", false)
	recent := h.Post(ada, general.ID, "recent")
	quoting, err := h.Messages.Quote(ada, old.ID, messages.QuoteRequest{ChannelID: general.ID, Markdown: "still true"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.reactions.React(ada, old.ID, "👍"); err != nil {
		t.Fatal(err)
	}

	h.Holds.Now = chat.Held{{Channels: []uuid.UUID{held.ID}}}
	h.Store.Events()
	removed, err := h.service.ExpireMessages(t.Context(), records.Expiry{Before: h.Now.Add(-24 * time.Hour)})
	if err != nil || removed != 2 {
		t.Fatalf("ExpireMessages = %d, %v; want the old thread with its reply", removed, err)
	}
	if got := h.Store.Events(); len(got) != 1 || got[0].Type != chat.MessagesExpired || got[0].Topic != chat.ChannelTopic(general.ID) {
		t.Errorf("events %+v, want the channel told once", got)
	}
	for _, id := range []uuid.UUID{old.ID, reply.ID} {
		if _, err := h.History.History(ada, id); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("an expired message is still there: %v", err)
		}
	}
	for _, id := range []uuid.UUID{recent.ID, keptHeld.ID} {
		if _, err := h.History.History(ada, id); err != nil {
			t.Errorf("a kept message is gone: %v", err)
		}
	}
	if q, _ := h.service.Message(ada, quoting.ID); q.Quote.MessageID != (uuid.UUID{}) || q.Quote.AuthorID != old.AuthorID {
		t.Errorf("a kept quote of an expired message: %+v", q.Quote)
	}
	if left, _ := h.service.ReactionsBy(t.Context(), old.AuthorID); len(left) != 0 {
		t.Errorf("reactions on an expired message stay: %v", left)
	}
	// A channel of its own: only its messages, once the hold is released.
	h.Holds.Now = nil
	removed, err = h.service.ExpireMessages(t.Context(), records.Expiry{Before: h.Now.Add(time.Hour), Channel: held.ID})
	if err != nil || removed != 1 {
		t.Errorf("channel ExpireMessages = %d, %v", removed, err)
	}
}

// attached are messages something of a module lives by.
type attached map[uuid.UUID]bool

func (a attached) To(_ context.Context, id uuid.UUID) (bool, error) { return a[id], nil }

func (a attached) Among(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !a[id] }), nil
}

// The thread of a message something lives by stays to the module, however
// many there are before one that goes; the module then removes it, unless
// a hold covers a message of the thread.
func TestRetentionLeavesAttachedThreadsToTheirModule(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	lives := attached{}
	h.Service.SetAttached(lives)
	for range 250 {
		lives[h.Post(ada, general.ID, "a document").ID] = true
	}
	root := h.Post(ada, general.ID, "one more")
	lives[root.ID] = true
	reply := h.Reply(ada, root, "a comment", false)
	plain := h.Post(ada, general.ID, "plain")
	h.Now = h.Now.Add(30 * 24 * time.Hour)
	if n, err := h.service.ExpireMessages(t.Context(), records.Expiry{Before: h.Now}); err != nil || n != 1 {
		t.Fatalf("removed %d, %v; want the plain message %s alone", n, err, plain.ID)
	}
	h.Holds.Now = chat.Held{{Custodians: []uuid.UUID{reply.AuthorID}}}
	if free, err := h.service.RemoveThread(t.Context(), root.ID); err != nil || free {
		t.Errorf("a held thread: %v %v", free, err)
	}
	h.Holds.Now = nil
	if free, err := h.service.RemoveThread(t.Context(), root.ID); err != nil || !free {
		t.Errorf("a free thread: %v %v", free, err)
	}
	if _, err := h.Store.MessageByID(t.Context(), reply.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("its reply: %v", err)
	}
	if free, err := h.service.RemoveThread(t.Context(), root.ID); err != nil || !free {
		t.Errorf("one that is gone: %v %v", free, err)
	}
}

// A person's export has every message they wrote with its text, a deleted
// one without; erasing them keeps their messages.
func TestAPersonsMessagesAreExportedAndKept(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	team := h.Channel(ada, "team", chat.KindPrivate)
	first := h.Post(ada, team.ID, "first")
	h.Post(ada, team.ID, "second")
	if err := h.Messages.Delete(ada, first.ID); err != nil {
		t.Fatal(err)
	}
	texts := func() []string {
		var out []string
		for m, err := range h.service.MessagesBy(t.Context(), adaID) {
			if err != nil {
				t.Fatal(err)
			}
			if m.System == nil {
				out = append(out, m.Text)
			}
		}
		return out
	}
	if got := texts(); len(got) != 2 || got[0] != "second" || got[1] != "" {
		t.Errorf("exported texts %q, want the second and the deleted one empty", got)
	}
	if err := h.service.EraseMember(t.Context(), adaID, nil); err != nil {
		t.Fatal(err)
	}
	if got := texts(); len(got) != 2 {
		t.Errorf("%d of the person's messages stay, want both", len(got))
	}
}

// A command they typed is in it with where and when it was, though
// another account's message shows it; that message's own text is not.
func TestATypedCommandIsExportedWithoutItsMessage(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	team := h.Channel(ada, "team", chat.KindPrivate)
	shown := chat.Message{ID: uuid.NewV7(), ChannelID: team.ID, AuthorID: uuid.NewV7(), CreatedAt: time.Now(),
		Command: &chat.Command{UserID: adaID, Text: "/ask a title", Workflow: "Ask"}}
	if err := h.Store.InsertMessage(t.Context(), shown); err != nil {
		t.Fatal(err)
	}
	var typed []records.AuthoredMessage
	for m, err := range h.service.MessagesBy(t.Context(), adaID) {
		if err != nil {
			t.Fatal(err)
		}
		if m.Typed {
			typed = append(typed, m)
		}
	}
	if len(typed) != 1 || typed[0].ID != shown.ID || typed[0].Text != "/ask a title" || typed[0].AuthorID != (uuid.UUID{}) {
		t.Errorf("typed %+v", typed)
	}
}

// The channels an erased person alone owned pass on, each with a system
// message and an audit entry: a private one to the member who joined it
// first and is no guest, never to an admin; one nobody is left in is
// archived; a public one to the admins. A co-owner who leaves while the
// erasure runs leaves it the sole owner, so its channel passes on too;
// an erasure run again changes and records nothing.
func TestAnErasedOwnersChannelsPassOn(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	_, adminID := h.Person(identity.RoleAdmin)
	_, guestID := h.Person(identity.RoleGuest)
	_, bobID := h.Member()
	_, carolID := h.Member()
	team := h.Channel(ada, "team", chat.KindPrivate)
	h.Now = h.Now.Add(time.Minute)
	if err := h.Store.InsertMember(t.Context(), chat.Member{ChannelID: team.ID, UserID: guestID, Role: chat.RoleMember, JoinedAt: h.Now}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{bobID, carolID} {
		h.Now = h.Now.Add(time.Minute)
		if _, err := h.Channels.AddMember(ada, team.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	alone := h.Channel(ada, "alone", chat.KindPrivate)
	town := h.Channel(ada, "town", chat.KindPublic)
	duo := coOwned(h, ada, bobID, carolID)

	for range 2 {
		if err := h.service.EraseMember(t.Context(), adaID, []uuid.UUID{adminID}); err != nil {
			t.Fatal(err)
		}
	}
	owners := func(id uuid.UUID) []uuid.UUID {
		got, err := h.Store.OwnersOfChannel(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(got, func(o uuid.UUID) bool { return o == adaID })
	}
	if got := owners(team.ID); !slices.Equal(got, []uuid.UUID{bobID}) {
		t.Errorf("private channel's owners %v, want the first member who is no guest", got)
	}
	if got := owners(town.ID); !slices.Equal(got, []uuid.UUID{adminID}) {
		t.Errorf("public channel's owners %v, want the admin", got)
	}
	if got := owners(duo.ID); !slices.Equal(got, []uuid.UUID{carolID}) {
		t.Errorf("owners %v of a channel whose co-owner left meanwhile, want its member", got)
	}
	if c, err := h.Store.ChannelByID(t.Context(), alone.ID); err != nil || !c.Archived() || len(owners(alone.ID)) != 0 {
		t.Errorf("channel nobody is left in: %+v, %v, want archived without a new owner", c, err)
	}
	page, err := h.Store.MessagesOfChannel(t.Context(), team.ID, uuid.Max(), 10, nil)
	if err != nil || page[0].System == nil || *page[0].System != (chat.System{Kind: chat.SystemAdded, UserID: bobID, Owner: true}) {
		t.Errorf("newest message in the private channel %+v, %v, want the hand-over", page[0], err)
	}
	if handed := handOvers(h); handed != 4 {
		t.Errorf("%d audit entries of hand-overs, want one for each channel, once", handed)
	}
}

// Erasing a person takes them off every poster list; each channel's
// readers are told at the channel's next position.
func TestAnErasedPosterLeavesTheLists(t *testing.T) {
	h := newHarness(t)
	owner, _, c := h.Announced(chat.DefaultPosting())
	_, bobID := h.Member()
	if _, err := h.Channels.SetPosters(owner, c.ID, []chat.Poster{{Kind: chat.PosterAccount, ID: bobID}}); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	if err := h.service.EraseMember(t.Context(), bobID, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := h.Service.Posters(owner, c.ID); err != nil || len(got) != 0 {
		t.Errorf("posters %+v, %v", got, err)
	}
	var told bool
	for _, ev := range h.Store.Events() {
		told = told || (ev.Type == chat.ChannelUpdated && ev.ChannelID == c.ID && ev.Seq > 0)
	}
	if !told {
		t.Error("no positioned channel.updated")
	}
}

// coOwned is a private channel of owner with member in it, co-owned by
// coOwner, who leaves it as the next write there holds it.
func coOwned(h *harness, owner context.Context, coOwner, member uuid.UUID) chat.ChannelView {
	h.T.Helper()
	c := h.Channel(owner, "duo", chat.KindPrivate)
	if _, err := h.Channels.AddMember(owner, c.ID, member); err != nil {
		h.T.Fatal(err)
	}
	if err := h.Store.MakeOwner(h.T.Context(), c.ID, coOwner, h.Now); err != nil {
		h.T.Fatal(err)
	}
	h.RemoveOnWrite(c.ID, coOwner)
	return c
}

// handOvers counts the audit entries of channels passed on.
func handOvers(h *harness) int {
	n := 0
	for _, e := range h.Audit.Entries() {
		if e.Details["reason"] == "owner_erased" {
			n++
		}
	}
	return n
}
