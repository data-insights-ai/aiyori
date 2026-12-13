// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// holdsCases are what chat.HoldStore and records.HoldStore hold of what
// legal holds keep.
var holdsCases = cases{
	{"a hold covers its channels, its custodians' messages and their direct conversations, in its time", coverage},
	{"a hold keeps a deleted message's text, files, reactions and who deleted it, and what was taken back, until released", keptDeletions},
	{"held messages, channels and counts are listed", heldListings},
	{"channels are found by name and by ids", heldChannelLookups},
	{"an erased person's marks on held messages are kept apart until released", erasedMarks},
}

// holdWorld is a public channel, a direct conversation of ada and bob, and
// a message in each by ada and bob at minutes 2 to 4.
type holdWorld struct {
	ada, bob, eve      uuid.UUID
	general, direct    chat.Channel
	byAda, byBob, inDM chat.Message
}

func newHoldWorld(t *testing.T, s Store) holdWorld {
	w := holdWorld{ada: uuid.NewV7(), bob: uuid.NewV7(), eve: uuid.NewV7()}
	w.general = channel(t, s, chat.KindPublic, "general", w.eve, 1)
	w.direct = channel(t, s, chat.KindDirect, "ada:bob", w.ada, 1)
	join(t, s, w.direct.ID, w.bob, chat.RoleMember, 1)
	join(t, s, w.general.ID, w.ada, chat.RoleMember, 1)
	join(t, s, w.general.ID, w.bob, chat.RoleMember, 1)
	w.byAda = post(t, s, w.general.ID, w.ada, uuid.UUID{}, 2)
	w.byBob = post(t, s, w.general.ID, w.bob, uuid.UUID{}, 3)
	w.inDM = post(t, s, w.direct.ID, w.bob, uuid.UUID{}, 4)
	return w
}

func coverage(t *testing.T, s Store) {
	ctx, w := t.Context(), newHoldWorld(t, s)
	for _, c := range []struct {
		name string
		held chat.Held
		want []uuid.UUID
	}{
		{"no hold", nil, nil},
		{"the channel", chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{w.general.ID}}}, []uuid.UUID{w.byAda.ID, w.byBob.ID}},
		{"ada as custodian", chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{w.ada}}}, []uuid.UUID{w.byAda.ID, w.inDM.ID}},
		{"from minute 3", chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{w.general.ID}, From: at(3)}}, []uuid.UUID{w.byBob.ID}},
		{"before minute 3", chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{w.general.ID}, To: at(3)}}, []uuid.UUID{w.byAda.ID}},
		{"two holds", chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{w.direct.ID}}, {ID: uuid.NewV7(), Custodians: []uuid.UUID{w.bob}, To: at(4)}},
			[]uuid.UUID{w.byBob.ID, w.inDM.ID}},
	} {
		all := []uuid.UUID{w.byAda.ID, w.byBob.ID, w.inDM.ID}
		if got := must(s.HeldAmong(ctx, all, c.held))(t); !sameSet(got, c.want) {
			t.Errorf("%s: held among %v, want %v", c.name, got, c.want)
		}
		for _, id := range all {
			if covered := must(s.Covered(ctx, id, c.held))(t); covered != slices.Contains(c.want, id) {
				t.Errorf("%s: %v covered %v", c.name, id, covered)
			}
		}
	}
	if err := s.InTx(ctx, func(ctx context.Context, tx chat.Store) error { return tx.LockHolds(ctx) }); err != nil {
		t.Errorf("the holds lock: %v", err)
	}
}

func keptDeletions(t *testing.T, s Store) {
	ctx, w := t.Context(), newHoldWorld(t, s)
	held := chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{w.general.ID}}}
	file := upload(t, s, w.general.ID, w.ada, "plan.pdf", "application/pdf", 10, 2)
	attach(t, s, file, w.byAda.ID)
	if err := s.InsertVersion(ctx, chat.Version{MessageID: w.byAda.ID, Number: 1, Markdown: "the plan", CreatedAt: at(2)}); err != nil {
		t.Fatal(err)
	}
	withholdParts(t, s, w)
	err := s.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		if err := tx.KeepDeleted(ctx, w.byAda.ID, w.eve, at(5)); err != nil {
			return err
		}
		if err := tx.DeleteVersions(ctx, w.byAda.ID); err != nil {
			return err
		}
		if err := tx.MarkMessageAttachmentsDeleted(ctx, w.byAda.ID, at(5)); err != nil {
			return err
		}
		return tx.MarkDeleted(ctx, w.byAda.ID, at(5))
	})
	if err != nil {
		t.Fatal(err)
	}
	keptParts(t, s, w)
	vs := must(s.VersionsOfMessages(ctx, []uuid.UUID{w.byAda.ID, w.byBob.ID}))(t)
	if len(vs) != 1 || len(vs[w.byAda.ID]) != 1 || vs[w.byAda.ID][0].Markdown != "the plan" {
		t.Errorf("the kept text: %+v", vs)
	}
	if d := must(s.HeldDeletions(ctx, []uuid.UUID{w.byAda.ID, w.byBob.ID}))(t); len(d) != 1 || d[w.byAda.ID].By != w.eve || !d[w.byAda.ID].At.Equal(at(5)) {
		t.Errorf("who deleted it: %+v", d)
	}
	if files := must(s.HeldAttachmentsOf(ctx, []uuid.UUID{w.byAda.ID}))(t); len(files[w.byAda.ID]) != 1 || files[w.byAda.ID][0].ID != file.ID {
		t.Errorf("the kept files: %+v", files)
	}
	if queued := must(s.DeletedAttachments(ctx, 10))(t); len(queued) != 0 {
		t.Errorf("the purge takes a kept file: %+v", queued)
	}
	if n := must(s.ReleaseUnheld(ctx, held))(t); n != 0 {
		t.Errorf("released while held: %d", n)
	}
	if n := must(s.ReleaseUnheld(ctx, nil))(t); n != 1 {
		t.Errorf("released with no hold: %d", n)
	}
	releasedParts(t, s, w)
	if queued := must(s.DeletedAttachments(ctx, 10))(t); len(queued) != 1 {
		t.Errorf("the purge after the release: %+v", queued)
	}
}

func heldListings(t *testing.T, s Store) {
	ctx, w := t.Context(), newHoldWorld(t, s)
	held := chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{w.bob}}}
	hold := held[0]
	if got := messageIDs(must(s.HeldMessagesAfter(ctx, hold, uuid.UUID{}, uuid.UUID{}, 10))(t)); !slices.Equal(got, []uuid.UUID{w.byBob.ID, w.inDM.ID}) {
		t.Errorf("held messages: %v", got)
	}
	if got := messageIDs(must(s.HeldMessagesAfter(ctx, hold, uuid.UUID{}, w.byBob.ID, 10))(t)); !slices.Equal(got, []uuid.UUID{w.inDM.ID}) {
		t.Errorf("after the first: %v", got)
	}
	if got := messageIDs(must(s.HeldMessagesAfter(ctx, hold, w.direct.ID, uuid.UUID{}, 10))(t)); !slices.Equal(got, []uuid.UUID{w.inDM.ID}) {
		t.Errorf("in the direct conversation: %v", got)
	}
	if got := must(s.HeldChannels(ctx, hold))(t); !sameSet(got, []uuid.UUID{w.general.ID, w.direct.ID}) {
		t.Errorf("held channels: %v", got)
	}
	file := upload(t, s, w.general.ID, w.bob, "a.txt", "text/plain", 1, 3)
	attach(t, s, file, w.byBob.ID)
	if _, err := s.InsertReaction(ctx, chat.Reaction{MessageID: w.byAda.ID, Emoji: "👍", UserID: w.bob, CreatedAt: at(5)}); err != nil {
		t.Fatal(err)
	}
	everything := chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{w.general.ID, w.direct.ID}}}
	if got := must(s.HeldCountsBy(ctx, w.bob, everything))(t); got != (records.HeldCounts{Messages: 2, Files: 1, Reactions: 1}) {
		t.Errorf("what bob wrote, uploaded and reacted with: %+v", got)
	}
	if got := must(s.HeldCountsBy(ctx, w.bob, nil))(t); got != (records.HeldCounts{}) {
		t.Errorf("with no hold: %+v", got)
	}
}

func heldChannelLookups(t *testing.T, s Store) {
	ctx, w := t.Context(), newHoldWorld(t, s)
	gear := channel(t, s, chat.KindPrivate, "gear", w.eve, 2)
	channel(t, s, chat.KindPublic, "other", w.eve, 2)
	if got := channelIDs(must(s.ChannelsNamed(ctx, "GE", 10))(t), chanID); !slices.Equal(got, []uuid.UUID{gear.ID, w.general.ID}) {
		t.Errorf("named ge…: %v", got)
	}
	if got := channelIDs(must(s.ChannelsNamed(ctx, "ge", 1))(t), chanID); len(got) != 1 {
		t.Errorf("one named ge…: %v", got)
	}
	got := channelIDs(must(s.ChannelsByIDs(ctx, []uuid.UUID{w.direct.ID, uuid.NewV7(), gear.ID}))(t), chanID)
	if !slices.Equal(got, sorted(w.direct.ID, gear.ID)) {
		t.Errorf("by ids: %v", got)
	}
}

// withholdParts gives ada's message bob's reaction, acknowledgement and
// answer,
// which its delete keeps for the hold, and takes eve's reaction back
// from bob's message while it is held.
func withholdParts(t *testing.T, s Store, w holdWorld) {
	ctx := t.Context()
	must(s.InsertReaction(ctx, chat.Reaction{MessageID: w.byAda.ID, Emoji: "👍", UserID: w.bob, CreatedAt: at(3)}))(t)
	must(s.InsertReaction(ctx, chat.Reaction{MessageID: w.byBob.ID, Emoji: "👀", UserID: w.eve, CreatedAt: at(3)}))(t)
	must(s.InsertAcknowledgement(ctx, chat.Acknowledgement{MessageID: w.byAda.ID, UserID: w.bob, At: at(3)}))(t)
	if !must(s.WithholdReaction(ctx, w.byBob.ID, "👀", w.eve, at(4)))(t) {
		t.Error("no reaction withheld")
	}
	if r := must(s.ReactionsOf(ctx, []uuid.UUID{w.byBob.ID}))(t); len(r) != 0 {
		t.Errorf("a withheld reaction in the chat: %+v", r)
	}
	p, err := s.HeldPartsOf(ctx, []uuid.UUID{w.byBob.ID})
	if r := p.Reactions[w.byBob.ID]; err != nil || len(r) != 1 || !r[0].WithdrawnAt.Equal(at(4)) {
		t.Errorf("the withheld reaction: %+v, %v", p, err)
	}
	answered(t, s, w.byAda.ID, w.bob)
}

// releasedParts checks that the release took what withholdParts left.
func releasedParts(t *testing.T, s Store, w holdWorld) {
	ctx, ids := t.Context(), []uuid.UUID{w.byAda.ID, w.byBob.ID}
	if r := must(s.ReactionsOf(ctx, ids))(t); len(r) != 0 {
		t.Errorf("the deleted message's reactions after the release: %+v", r)
	}
	if a := must(s.AcknowledgementsOf(ctx, ids))(t); len(a) != 0 {
		t.Errorf("its acknowledgements after the release: %+v", a)
	}
	if p, err := s.HeldPartsOf(ctx, ids); err != nil || len(p.Reactions)+len(p.Acknowledgements)+len(p.Answers) != 0 {
		t.Errorf("what the hold kept apart, after the release: %+v %v", p, err)
	}
}

// keptParts checks that deleting ada's held message moved its reaction,
// acknowledgement and answer out of the chat for the hold.
func keptParts(t *testing.T, s Store, w holdWorld) {
	ctx := t.Context()
	if r := must(s.ReactionsOf(ctx, []uuid.UUID{w.byAda.ID}))(t); len(r) != 0 {
		t.Errorf("a deleted held message's reactions in the chat: %+v", r)
	}
	if a := must(s.AnswersOfMessages(ctx, []uuid.UUID{w.byAda.ID}))(t); len(a) != 0 {
		t.Errorf("a deleted held message's answers in the chat: %+v", a)
	}
	p, err := s.HeldPartsOf(ctx, []uuid.UUID{w.byAda.ID})
	id := w.byAda.ID
	if err != nil || len(p.Reactions[id]) != 1 || len(p.Acknowledgements[id]) != 1 || len(p.Answers[id]) != 1 || !p.Reactions[id][0].WithdrawnAt.IsZero() {
		t.Errorf("its reactions, acknowledgements and answers kept for the hold: %+v %v", p, err)
	}
}

// answered gives the message a button, which person answers.
func answered(t *testing.T, s Store, messageID, person uuid.UUID) {
	t.Helper()
	i := chat.Interaction{MessageID: messageID, UpdatedAt: at(3), PerPerson: true,
		UI: rich.UI{Components: []rich.Component{{ID: "ok", Component: "Button", Label: "OK", Action: "ok"}}}}
	if err := s.InsertInteraction(t.Context(), i); err != nil {
		t.Fatal(err)
	}
	must(s.InsertInteractionAnswer(t.Context(), chat.InteractionAnswer{MessageID: messageID, UserID: person, Action: "ok", AnsweredAt: at(3)}))(t)
}

// An erased person's reactions, acknowledgements and answers on held
// messages leave the chat for the hold, the others go; the release takes
// the kept ones.
func erasedMarks(t *testing.T, s Store) {
	ctx, w := t.Context(), newHoldWorld(t, s)
	held := chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{w.general.ID}}}
	ids := []uuid.UUID{w.byAda.ID, w.inDM.ID}
	for _, id := range ids {
		must(s.InsertReaction(ctx, chat.Reaction{MessageID: id, Emoji: "👍", UserID: w.bob, CreatedAt: at(5)}))(t)
		must(s.InsertAcknowledgement(ctx, chat.Acknowledgement{MessageID: id, UserID: w.bob, At: at(5)}))(t)
		answered(t, s, id, w.bob)
	}
	if err := errors.Join(s.DeleteReactionsBy(ctx, w.bob, held), s.DeleteAcknowledgementsBy(ctx, w.bob, held), s.ErasePersonal(ctx, w.bob, held)); err != nil {
		t.Fatal(err)
	}
	r, a := must(s.ReactionsOf(ctx, ids))(t), must(s.AcknowledgementsOf(ctx, ids))(t)
	if answers := must(s.AnswersOfMessages(ctx, ids))(t); len(r)+len(a)+len(answers) != 0 {
		t.Errorf("an erased person's marks in the chat: %+v %+v %+v", r, a, answers)
	}
	p := must(s.HeldPartsOf(ctx, ids))(t)
	if len(p.Reactions[w.byAda.ID]) != 1 || len(p.Acknowledgements[w.byAda.ID]) != 1 || len(p.Answers[w.byAda.ID]) != 1 || len(p.Answers[w.inDM.ID]) != 0 {
		t.Errorf("kept for the hold, only on the held message: %+v", p)
	}
	must(s.ReleaseUnheld(ctx, nil))(t)
	if p := must(s.HeldPartsOf(ctx, ids))(t); len(p.Reactions)+len(p.Acknowledgements)+len(p.Answers) != 0 {
		t.Errorf("kept after the release: %+v", p)
	}
}
