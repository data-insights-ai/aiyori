// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// retentionCases are what a records.RetentionStore holds of retention, a
// person's data and their erasure.
var retentionCases = cases{
	{"expired threads are found but held ones, and deleted with what hangs on them", expiredThreads},
	{"an author's messages and a person's reactions are listed", authoredMessages},
	{"an owner's channels are listed and get another owner", ownedChannels},
	{"a person's data is read, and their personal rows erased", personalData},
}

func expiredThreads(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	other := channel(t, s, chat.KindPublic, "other", ada, 1)
	old, held, elsewhere := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 3), post(t, s, other.ID, ada, uuid.UUID{}, 4)
	reply := post(t, s, c.ID, bob, old.ID, 21)
	post(t, s, c.ID, bob, held.ID, 22)
	post(t, s, c.ID, ada, uuid.UUID{}, 20)
	holds := chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{bob}}}
	got := must(s.ExpiredRoots(ctx, at(10), uuid.UUID{}, chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{bob}, To: at(22)}}, records.ExpiredRoot{}, 10))(t)
	same := func(a, b records.ExpiredRoot) bool {
		return a.ID == b.ID && a.ChannelID == b.ChannelID && a.CreatedAt.Equal(b.CreatedAt)
	}
	want := []records.ExpiredRoot{{ID: held.ID, ChannelID: c.ID, CreatedAt: at(3)}, {ID: elsewhere.ID, ChannelID: other.ID, CreatedAt: at(4)}}
	if !slices.EqualFunc(got, want, same) {
		t.Errorf("expired, but the thread whose reply a hold covers: %v, want %v", got, want)
	}
	if got := must(s.ExpiredRoots(ctx, at(10), uuid.UUID{}, nil, want[0], 10))(t); !slices.EqualFunc(got, want[1:], same) {
		t.Errorf("those behind the first: %v, want %v", got, want[1:])
	}
	if got := must(s.HeldThreads(ctx, []uuid.UUID{old.ID, elsewhere.ID}, holds))(t); !slices.Equal(got, []uuid.UUID{old.ID}) {
		t.Errorf("held for a reply: %v, want %v alone", got, old.ID)
	}
	if got := must(s.ExpiredRoots(ctx, at(10), c.ID, holds, records.ExpiredRoot{}, 10))(t); len(got) != 0 {
		t.Errorf("expired in general, both threads held: %v", got)
	}
	if got := must(s.ExpiredRoots(ctx, at(10), uuid.UUID{}, nil, records.ExpiredRoot{}, 1))(t); len(got) != 1 || got[0].ID != old.ID {
		t.Errorf("the oldest one: %v", got)
	}
	quote := chat.Message{
		ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: bob, CreatedAt: at(23),
		Quote: chat.Quote{MessageID: old.ID, AuthorID: ada, CreatedAt: old.CreatedAt},
	}
	if err := s.InsertMessage(ctx, quote); err != nil {
		t.Fatal(err)
	}
	file := upload(t, s, c.ID, bob, "a.txt", "text/plain", 1, 21)
	attach(t, s, file, reply.ID)
	must(s.InsertReaction(ctx, chat.Reaction{MessageID: old.ID, Emoji: "👍", UserID: bob, CreatedAt: at(24)}))(t)
	if n, err := s.DeleteThreads(ctx, []uuid.UUID{old.ID}, at(30)); err != nil || n != 2 {
		t.Errorf("deleted the thread: %d, %v", n, err)
	}
	for _, id := range []uuid.UUID{old.ID, reply.ID} {
		if _, err := s.MessageByID(ctx, id); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("%v after its thread was deleted: %v", id, err)
		}
	}
	if q := must(s.MessageByID(ctx, quote.ID))(t).Quote; q.MessageID != (uuid.UUID{}) || q.AuthorID != ada || !q.CreatedAt.Equal(old.CreatedAt) {
		t.Errorf("the quote is unlinked and keeps author and time: %+v", q)
	}
	if a := must(s.AttachmentByID(ctx, file.ID))(t); a.DeletedAt == nil || !a.DeletedAt.Equal(at(30)) {
		t.Errorf("the reply's file goes to the purge: %+v", a)
	}
	if r := must(s.ReactionsOf(ctx, []uuid.UUID{old.ID}))(t); len(r) != 0 {
		t.Errorf("the reactions are gone: %v", r)
	}
}

func authoredMessages(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	first, second := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 3)
	third := post(t, s, c.ID, ada, first.ID, 4)
	post(t, s, c.ID, bob, uuid.UUID{}, 5)
	if got := messageIDs(must(s.MessagesByAuthor(ctx, ada, uuid.Max(), 10))(t)); !slices.Equal(got, []uuid.UUID{third.ID, second.ID, first.ID}) {
		t.Errorf("ada's messages: %v", got)
	}
	if got := messageIDs(must(s.MessagesByAuthor(ctx, ada, third.ID, 1))(t)); !slices.Equal(got, []uuid.UUID{second.ID}) {
		t.Errorf("one older than the third: %v", got)
	}
	// A command ada typed that a workflow's message shows is hers, not the message.
	shown := chat.Message{ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: bob, CreatedAt: at(6),
		Command: &chat.Command{UserID: ada, Text: "/deploy now", Workflow: "Deploy"}}
	if err := s.InsertMessage(ctx, shown); err != nil {
		t.Fatal(err)
	}
	if got := messageIDs(must(s.CommandsByUser(ctx, ada, uuid.Max(), 10))(t)); !slices.Equal(got, []uuid.UUID{shown.ID}) {
		t.Errorf("ada's commands: %v", got)
	}
	if got := must(s.CommandsByUser(ctx, ada, shown.ID, 10))(t); len(got) != 0 {
		t.Errorf("older than the only one: %v", got)
	}
	react(t, s, second.ID, bob, "🎉", 7)
	react(t, s, first.ID, bob, "👍", 6)
	if got := must(s.ReactionsByUser(ctx, bob))(t); len(got) != 2 || got[0].MessageID != first.ID || got[1].Emoji != "🎉" {
		t.Errorf("bob's reactions, oldest first: %+v", got)
	}
	if err := s.MarkDeleted(ctx, second.ID, at(8)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.ReactionsByUser(ctx, bob))(t); len(got) != 1 || got[0].MessageID != first.ID {
		t.Errorf("bob's reactions but on a deleted message: %+v", got)
	}
}

func ownedChannels(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	alone, shared := channel(t, s, chat.KindPublic, "alone", ada, 1), channel(t, s, chat.KindPrivate, "shared", ada, 1)
	channel(t, s, chat.KindDirect, "ada:bob", ada, 1)
	join(t, s, shared.ID, bob, chat.RoleOwner, 2)
	if got := must(s.OwnedChannels(ctx, ada))(t); !slices.Equal(got, sorted(alone.ID, shared.ID)) {
		t.Errorf("ada's channels, no direct one: %v", got)
	}
	if err := s.MakeOwner(ctx, alone.ID, bob, at(3)); err != nil {
		t.Fatal(err)
	}
	if m := must(s.Member(ctx, alone.ID, bob))(t); m.Role != chat.RoleOwner || !m.JoinedAt.Equal(at(3)) {
		t.Errorf("bob, added as owner: %+v", m)
	}
	if err := s.MakeOwner(ctx, shared.ID, ada, at(4)); err != nil {
		t.Fatal(err)
	}
	join(t, s, alone.ID, uuid.NewV7(), chat.RoleMember, 5)
	if got := must(s.OwnedChannels(ctx, bob))(t); !sameSet(got, []uuid.UUID{alone.ID, shared.ID}) {
		t.Errorf("after bob became an owner: %v", got)
	}
}

func personalData(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 2)
	m := post(t, s, c.ID, ada, uuid.UUID{}, 3)
	must(s.InsertAcknowledgement(ctx, chat.Acknowledgement{MessageID: m.ID, UserID: bob, At: at(4)}))(t)
	file := upload(t, s, c.ID, bob, "a.txt", "text/plain", 1, 5)
	if err := s.SetChannelPosters(ctx, c.ID, []chat.Poster{{Kind: chat.PosterAccount, ID: bob}}, at(6)); err != nil {
		t.Fatal(err)
	}
	got := must(s.PersonalData(ctx, bob))(t)
	if len(got.Memberships) != 1 || got.Memberships[0].ChannelID != c.ID || got.Status != nil {
		t.Errorf("bob's memberships and status: %+v", got)
	}
	if len(got.Acknowledged) != 1 ||
		got.Acknowledged[0] != (records.MessageMark{MessageID: m.ID, ChannelID: c.ID, At: got.Acknowledged[0].At}) || !got.Acknowledged[0].At.Equal(at(4)) {
		t.Errorf("bob's acknowledgements: %+v", got.Acknowledged)
	}
	if len(got.Files) != 1 || got.Files[0].ID != file.ID {
		t.Errorf("bob's files: %+v", got.Files)
	}
	if len(got.Posting) != 1 || got.Posting[0].ChannelID != c.ID || !got.Posting[0].Since.Equal(at(6)) {
		t.Errorf("bob's poster lists: %+v", got.Posting)
	}
	if err := s.FollowThread(ctx, m.ID, bob, uuid.UUID{}, false); err != nil {
		t.Fatal(err)
	}
	// A hold from minute 8 keeps bob's answer to the later form.
	free, kept := interaction(t, s, c, ada, 7), interaction(t, s, c, ada, 8)
	for _, i := range []chat.Interaction{free, kept} {
		must(s.InsertInteractionAnswer(ctx, chat.InteractionAnswer{MessageID: i.MessageID, UserID: bob, Action: "ok", AnsweredAt: at(9)}))(t)
	}
	held := chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{c.ID}, From: at(8)}}
	if err := s.ErasePersonal(ctx, bob, held); err != nil {
		t.Fatal(err)
	}
	if f := must(s.FollowsAmong(ctx, bob, []uuid.UUID{m.ID}))(t); len(f) != 0 {
		t.Errorf("bob's follows after the erasure: %v", f)
	}
	if got := must(s.PersonalData(ctx, bob))(t); len(got.Answers) != 0 {
		t.Errorf("bob's answers after the erasure: %+v", got.Answers)
	}
	if p := must(s.HeldPartsOf(ctx, []uuid.UUID{free.MessageID, kept.MessageID}))(t); len(p.Answers) != 1 || len(p.Answers[kept.MessageID]) != 1 {
		t.Errorf("bob's answers kept for the hold: %+v, want the held one", p.Answers)
	}
	// A deleted message's marks are no longer the person's in the export.
	if err := s.MarkDeleted(ctx, kept.MessageID, at(10)); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkDeleted(ctx, m.ID, at(10)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.PersonalData(ctx, bob))(t); len(got.Answers)+len(got.Acknowledged) != 0 {
		t.Errorf("bob's answers and acknowledgements of deleted messages: %+v %+v", got.Answers, got.Acknowledged)
	}
}
