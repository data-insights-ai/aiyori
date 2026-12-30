// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// visitorCases are what a records.VisitorStore holds of a demo visitor's
// erasure.
var visitorCases = cases{
	{"a visitor's messages, the answers to them and their trace, but held ones", visitorMessages},
	{"a visitor's reactions, acknowledgements, files and memberships go, held ones to the hold", visitorLeftovers},
}

func visitorMessages(t *testing.T, s Store) {
	ctx, ada, visitor, bot := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	general := channel(t, s, chat.KindPublic, "general", ada, 1)
	mine := channel(t, s, chat.KindPrivate, "mine", visitor, 1)
	asked := post(t, s, general.ID, visitor, uuid.UUID{}, 2)
	answered := answer(t, s, asked, bot, visitor, chat.AnswerDone, 3)
	reply := post(t, s, general.ID, ada, asked.ID, 4)
	kept := post(t, s, general.ID, visitor, uuid.UUID{}, 5)
	inMine := post(t, s, mine.ID, visitor, uuid.UUID{}, 6)
	post(t, s, general.ID, ada, uuid.UUID{}, 7)
	shown := chat.Message{ID: uuid.NewV7(), ChannelID: general.ID, AuthorID: bot, CreatedAt: at(8),
		Command: &chat.Command{UserID: visitor, Text: "/deploy now", Workflow: "Deploy"}}
	if err := s.InsertMessage(ctx, shown); err != nil {
		t.Fatal(err)
	}
	followUp := post(t, s, general.ID, ada, shown.ID, 9)
	held := chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{visitor}, From: at(5), To: at(6)}}
	got := must(s.VisitorMessages(ctx, visitor, held, uuid.UUID{}, 10))(t)
	want := []uuid.UUID{asked.ID, answered.ID, inMine.ID, shown.ID}
	if ids := rootIDs(got); !sameSet(ids, want) {
		t.Errorf("the visitor's messages, answers and commands, without the held one: %v, want %v", ids, want)
	}
	for _, r := range got {
		if r.ID == inMine.ID && r.ChannelID != mine.ID {
			t.Errorf("with its channel: %+v", r)
		}
	}
	if ids := rootIDs(must(s.VisitorMessages(ctx, visitor, held, answered.ID, 10))(t)); !slices.Equal(ids, []uuid.UUID{inMine.ID, shown.ID}) {
		t.Errorf("those behind the answer: %v, want %v and %v", ids, inMine.ID, shown.ID)
	}
	trace := must(s.VisitorTrace(ctx, visitor, held))(t)
	if ids := rootIDs(trace); !sameSet(ids, []uuid.UUID{asked.ID, answered.ID, reply.ID, inMine.ID, shown.ID, followUp.ID}) {
		t.Errorf("the trace with the threads they start, without the held %v: %v", kept.ID, ids)
	}
	if got := must(s.ChannelsCreatedBy(ctx, visitor))(t); len(got) != 1 || got[0] != mine.ID {
		t.Errorf("the channels the visitor created: %v", got)
	}
}

func visitorLeftovers(t *testing.T, s Store) {
	ctx, ada, visitor := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	join(t, s, c.ID, visitor, chat.RoleMember, 1)
	free, held := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 5)
	for _, m := range []chat.Message{free, held} {
		react(t, s, m.ID, visitor, "👍", 6)
		must(s.InsertAcknowledgement(ctx, chat.Acknowledgement{MessageID: m.ID, UserID: visitor, At: at(6)}))(t)
	}
	holds := chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{c.ID}, From: at(5)}}
	if err := s.DeleteReactionsBy(ctx, visitor, holds); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAcknowledgementsBy(ctx, visitor, holds); err != nil {
		t.Fatal(err)
	}
	r, a := must(s.ReactionsOf(ctx, []uuid.UUID{free.ID, held.ID}))(t), must(s.AcknowledgementsOf(ctx, []uuid.UUID{free.ID, held.ID}))(t)
	if len(r)+len(a) != 0 {
		t.Errorf("reactions and acknowledgements left in the chat: %v %v", r, a)
	}
	p := must(s.HeldPartsOf(ctx, []uuid.UUID{free.ID, held.ID}))(t)
	if len(p.Reactions) != 1 || len(p.Reactions[held.ID]) != 1 || len(p.Acknowledgements[held.ID]) != 1 {
		t.Errorf("kept for the hold: %+v", p)
	}
	loose, attached := upload(t, s, c.ID, visitor, "a", "text/plain", 1, 7), upload(t, s, c.ID, visitor, "b", "text/plain", 1, 7)
	attach(t, s, attached, free.ID)
	if err := s.ReleaseUploadsBy(ctx, visitor, at(8)); err != nil {
		t.Fatal(err)
	}
	if a := must(s.AttachmentByID(ctx, loose.ID))(t); a.DeletedAt == nil || !a.DeletedAt.Equal(at(8)) {
		t.Errorf("the loose upload: %+v", a)
	}
	if a := must(s.AttachmentByID(ctx, attached.ID))(t); a.DeletedAt != nil {
		t.Errorf("the attached file: %+v", a)
	}
	if got := must(s.ForgetMember(ctx, visitor, nil))(t); len(got) != 1 || got[0] != c.ID {
		t.Errorf("the channels it was in: %v", got)
	}
	if n := must(s.CountMembers(ctx, c.ID))(t); n != 1 {
		t.Errorf("members after: %d", n)
	}
}

func rootIDs(rs []records.ExpiredRoot) []uuid.UUID {
	out := make([]uuid.UUID, len(rs))
	for i, r := range rs {
		out[i] = r.ID
	}
	return out
}
