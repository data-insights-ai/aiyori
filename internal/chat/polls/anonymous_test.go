// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// voters adds n members to h's channel.
func (h *harness) voters(n int) ([]context.Context, []uuid.UUID) {
	h.T.Helper()
	var ctxs []context.Context
	var ids []uuid.UUID
	for range n {
		ctx, id := h.Member()
		_, err := h.Channels.Join(ctx, h.channel)
		if err != nil {
			h.T.Fatal(err)
		}
		ctxs, ids = append(ctxs, ctx), append(ids, id)
	}
	return ctxs, ids
}

// view is the poll of m as ctx sees it.
func (h *harness) view(ctx context.Context, m chat.MessageView) *chat.InteractionView {
	h.T.Helper()
	v, err := h.Service.Message(ctx, m.ID)
	if err != nil || v.Interaction == nil || v.Interaction.Poll == nil {
		h.T.Fatalf("read the poll: %+v, %v", v.Interaction, err)
	}
	return v.Interaction
}

func votesOf(p *chat.PollView) []int {
	var out []int
	for _, o := range p.Options {
		out = append(out, o.Votes)
	}
	return out
}

func anonymous(votes chat.PollVotes) chat.NewPoll {
	return chat.NewPoll{Options: []string{"Red", "Green", "Blue"}, Ballot: chat.BallotAnonymous, Votes: votes}
}

func TestAnAnonymousVoteReachesNoSenderAndIsNotAuditedWhenCast(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.ada, "Which color?", anonymous(chat.VotesChangeable))
	if p := m.Interaction.Poll; p.Ballot != chat.BallotAnonymous || !p.Linkable {
		t.Fatalf("posted %+v, want anonymous and linkable until closing", p)
	}
	h.Store.Events()
	before := len(h.Audit.Entries())
	got, err := h.vote(h.bob, m, false, "2")
	if err != nil {
		t.Fatal(err)
	}
	if p := got.Interaction.Poll; !p.Voted || p.Mine != nil || !p.CanChange || got.Interaction.CanAnswer || got.Interaction.Answers.Mine != nil {
		t.Errorf("bob's view %+v, %+v: want voted, changeable, and no choice shown", p, got.Interaction.Answers)
	}
	_, err = h.vote(h.bob, m, false, "1")
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a second vote: %v, want 409", err)
	}
	events := h.Store.Events()
	if len(events) != 0 {
		t.Errorf("events %v, want none: no interaction.answered, and the counts do not show yet", chattest.Topics(events))
	}
	entries := h.Audit.Entries()
	if len(entries) != before {
		t.Errorf("audited %v when cast, want nothing until closing", h.Audit.Actions())
	}
	// Not even the sender lists who chose what.
	_, err = h.forms.InteractionAnswers(h.ada, m.ID, uuid.UUID{}, 0)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("the sender lists the votes: %v, want 403", err)
	}
	_, err = h.forms.InteractionAnswerOf(h.ada, m.ID, h.bobID)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("the sender reads bob's vote: %v, want 403", err)
	}
	if !h.forms.Anonymous(h.ada, m.ID) {
		t.Error("the poll does not say it is anonymous")
	}
}

// An anonymous poll shows no count and no voters while it is open, and
// a vote emits no event: any count that changed would tell how the
// latest voters chose. Closing shows them.
func TestAnAnonymousPollShowsItsCountsOnlyAtClosing(t *testing.T) {
	h := newHarness(t)
	people, _ := h.voters(2)
	m := h.poll(h.ada, "Which color?", anonymous(chat.VotesChangeable))
	h.Store.Events()
	votes := []struct {
		ctx     context.Context
		replace bool
		choice  string
	}{{h.bob, false, "1"}, {h.cyd, false, "2"}, {people[0], false, "2"}, {h.bob, true, "3"}, {people[1], false, "1"}, {h.cyd, true, "1"}}
	for _, v := range votes {
		_, err := h.vote(v.ctx, m, v.replace, v.choice)
		if err != nil {
			t.Fatal(err)
		}
		events := h.Store.Events()
		if len(events) != 0 {
			t.Errorf("a vote for %s emitted %v, want nothing", v.choice, chattest.Topics(events))
		}
		p := h.view(h.ada, m).Poll
		if p.CountsShown || p.Voters != 0 || !slices.Equal(votesOf(p), []int{0, 0, 0}) {
			t.Errorf("after a vote for %s: counts %v of %d voters (shown %v), want nothing shown", v.choice, votesOf(p), p.Voters, p.CountsShown)
		}
	}
	got, err := h.forms.UpdateInteraction(h.ada, m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	if p := got.Interaction.Poll; !p.CountsShown || !slices.Equal(votesOf(p), []int{2, 1, 1}) || p.Voters != 4 || p.Linkable {
		t.Errorf("closed: counts %v of %d voters, linkable %v; want 2 1 1 of 4, not linkable", votesOf(p), p.Voters, p.Linkable)
	}
}

func TestAnAnonymousPollOfFewerThanThreeNeverShowsItsCounts(t *testing.T) {
	for _, n := range []int{1, 2} {
		h := newHarness(t)
		m := h.poll(h.ada, "Which color?", anonymous(chat.VotesFinal))
		for _, ctx := range []context.Context{h.bob, h.cyd}[:n] {
			_, err := h.vote(ctx, m, false, "1")
			if err != nil {
				t.Fatal(err)
			}
		}
		got, err := h.forms.UpdateInteraction(h.ada, m.ID, chat.InteractionChange{Close: true})
		if err != nil {
			t.Fatal(err)
		}
		if p := got.Interaction.Poll; p.CountsShown || !slices.Equal(votesOf(p), []int{0, 0, 0}) || p.Voters != n {
			t.Errorf("closed with %d voters: %+v, want how many voted and no counts", n, p)
		}
	}
}

// Only people vote on an anonymous poll: a count of the few other
// accounts that voted would show their choice. A service account's or
// an assistant's vote is refused, and the counts are people's.
func TestOnlyPeopleVoteOnAnAnonymousPoll(t *testing.T) {
	ada, bob, cyd, dan, service, assistant := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	accounts := assistants.AssistantAccounts{
		Accounts:   chattest.Accounts{ada: true, bob: true, cyd: true, dan: true, service: true, assistant: true},
		Services:   map[uuid.UUID]bool{service: true},
		Assistants: map[uuid.UUID]bool{assistant: true},
	}
	store := chattest.NewStore()
	svc := chat.NewService(store, accounts, membackend.New())
	answers := forms.New(svc, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	c, err := channels.New(svc, store).CreateChannel(as(ada), channels.NewChannel{Name: "plans", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{bob, cyd, dan, service, assistant} {
		_, err := channels.New(svc, store).AddMember(as(ada), c.ID, id)
		if err != nil {
			t.Fatalf("add %v: %v", id, err)
		}
	}
	p := anonymous(chat.VotesFinal)
	m, err := messages.New(svc, store).Post(as(ada), c.ID, chat.NewMessage{Markdown: "Which color?", Poll: &p})
	if err != nil {
		t.Fatal(err)
	}
	vote := func(id uuid.UUID, value string) error {
		_, err := answers.Answer(as(id), m.ID, chat.Answering{
			Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{value}}},
		})
		return err
	}
	for _, id := range []uuid.UUID{service, assistant} {
		err := vote(id, "2")
		if !errors.Is(err, chat.ErrForbidden) {
			t.Errorf("a vote of a non-person account: %v, want 403", err)
		}
	}
	for _, id := range []uuid.UUID{bob, cyd, dan} {
		err := vote(id, "1")
		if err != nil {
			t.Fatal(err)
		}
	}
	closed, err := answers.UpdateInteraction(as(ada), m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := closed.Interaction.Poll; got.Voters != 3 || !slices.Equal(votesOf(got), []int{3, 0, 0}) {
		t.Errorf("closed: counts %v of %d voters, want the three people's", votesOf(got), got.Voters)
	}
}

func TestClosingLeavesNoRowThatLinksAVoterToAChoice(t *testing.T) {
	for _, votes := range []chat.PollVotes{chat.VotesChangeable, chat.VotesFinal} {
		t.Run(string(votes), func(t *testing.T) { closeAndCheck(t, votes) })
	}
}

// closeAndCheck closes an anonymous poll of three voters under a hold,
// which keeps who voted, never what, and checks what is left of it.
func closeAndCheck(t *testing.T, votes chat.PollVotes) {
	h := newHarness(t)
	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{h.channel}}
	h.Holds.Now = chat.Held{hold}
	people, ids := h.voters(1)
	m := h.poll(h.ada, "Which color?", anonymous(votes))
	for ctx, choice := range map[context.Context]string{h.bob: "1", h.cyd: "2", people[0]: "2"} {
		_, err := h.vote(ctx, m, false, choice)
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := h.forms.UpdateInteraction(h.ada, m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	want := slices.SortedFunc(slices.Values([]uuid.UUID{h.bobID, h.cydID, ids[0]}), uuid.UUID.Compare)
	voters, counters, filed, secret := h.Store.ChoicesOf(m.ID)
	if !slices.Equal(voters, want) || !maps.Equal(counters, map[string]int{"1": 1, "2": 2}) || filed != 0 || secret {
		t.Errorf("kept voters %v, counters %v, %d filed choices, a secret %v; want the voters, the counts, nothing else",
			voters, counters, filed, secret)
	}
	audited := h.votersAudited()
	if !slices.Equal(audited, want) {
		t.Errorf("audited voters %v, want %v", audited, want)
	}
	if slices.Contains(h.Audit.Actions(), audit.InteractionAnswered) {
		t.Errorf("audited %v, want no answer", h.Audit.Actions())
	}
	held := h.held(hold, m)
	shown := map[string]int{"1": 1, "2": 2}
	if held.Anonymous == nil || !slices.Equal(held.Anonymous.Voters, want) || !maps.Equal(held.Anonymous.Counts, shown) || len(held.Answers) != 0 {
		t.Errorf("the hold keeps %+v and answers %+v", held.Anonymous, held.Answers)
	}
}

// votersAudited are the actors of poll.voted, by account; each entry
// names the channel and nothing else.
func (h *harness) votersAudited() []uuid.UUID {
	var out []uuid.UUID
	for _, e := range h.Audit.Entries() {
		if e.Action != audit.PollVoted {
			continue
		}
		out = append(out, e.Actor)
		if len(e.Details) != 1 || e.Details["channelId"] != h.channel.String() {
			h.T.Errorf("audit details %v, want the channel only", e.Details)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out
}

// held is m as the hold's export has it.
func (h *harness) held(hold chat.Hold, m chat.MessageView) records.HeldMessage {
	h.T.Helper()
	for hm, err := range records.New(h.Service, h.Store).HeldMessages(h.T.Context(), hold, h.channel, uuid.UUID{}) {
		if err != nil {
			h.T.Fatal(err)
		}
		if hm.ID == m.ID {
			return hm
		}
	}
	h.T.Fatal("the hold has no poll")
	return records.HeldMessage{}
}

func TestTheRoundSealsAnAnonymousPollAtItsTime(t *testing.T) {
	h := newHarness(t)
	closes := h.Now.Add(time.Hour)
	p := anonymous(chat.VotesChangeable)
	p.ClosesAt = &closes
	m := h.poll(h.ada, "Which color?", p)
	_, err := h.vote(h.bob, m, false, "3")
	if err != nil {
		t.Fatal(err)
	}
	h.Now = closes
	n, err := h.polls.Round(h.ada)
	if err != nil || n != 1 {
		t.Fatalf("the round: %d, %v", n, err)
	}
	_, counters, filed, secret := h.Store.ChoicesOf(m.ID)
	if filed != 0 || secret || counters["3"] != 1 {
		t.Errorf("after the round: counters %v, %d filed, secret %v", counters, filed, secret)
	}
	e := h.Audit.Last(t)
	if e.Action != audit.PollVoted || e.Actor != h.bobID {
		t.Errorf("audited %+v, want bob voted", e)
	}
}

// A deleted poll a hold keeps is sealed as at its closing, and its
// voters are audited then.
func TestDeletingAHeldAnonymousPollSealsIt(t *testing.T) {
	h := newHarness(t)
	h.Holds.Now = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{h.channel}}}
	m := h.poll(h.ada, "Which color?", anonymous(chat.VotesChangeable))
	_, err := h.vote(h.bob, m, false, "1")
	if err != nil {
		t.Fatal(err)
	}
	err = h.Messages.Delete(h.ada, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	voters, counters, filed, secret := h.Store.ChoicesOf(m.ID)
	if filed != 0 || secret || counters["1"] != 1 || !slices.Equal(voters, []uuid.UUID{h.bobID}) {
		t.Errorf("the held deleted poll keeps voters %v, counters %v, %d filed, secret %v", voters, counters, filed, secret)
	}
	audited := h.votersAudited()
	if !slices.Equal(audited, []uuid.UUID{h.bobID}) {
		t.Errorf("audited voters %v, want bob", audited)
	}
}

// An erased voter's choice still counts, so the voters closing shows
// count them too, as a number: they match the counts.
func TestAnErasedVoterStillCountsAtClosing(t *testing.T) {
	h := newHarness(t)
	people, ids := h.voters(1)
	m := h.poll(h.ada, "Which color?", anonymous(chat.VotesChangeable))
	for _, ctx := range []context.Context{h.bob, h.cyd, people[0]} {
		_, err := h.vote(ctx, m, false, "2")
		if err != nil {
			t.Fatal(err)
		}
	}
	err := h.Store.ErasePersonal(t.Context(), ids[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.forms.UpdateInteraction(h.ada, m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	p := got.Interaction.Poll
	if p.Voters != 3 || !p.CountsShown || !slices.Equal(votesOf(p), []int{0, 3, 0}) {
		t.Errorf("closed: counts %v of %d voters, want 0 3 0 of 3", votesOf(p), p.Voters)
	}
	audited := h.votersAudited()
	if !slices.Equal(audited, slices.SortedFunc(slices.Values([]uuid.UUID{h.bobID, h.cydID}), uuid.UUID.Compare)) {
		t.Errorf("audited %v, want bob and cyd, not the erased voter", audited)
	}
}

// An anonymous vote settles no reminder, since notify would keep when it
// was settled; closing settles it for everyone it went to, voters too.
func TestAnAnonymousVoteSettlesItsReminderOnlyAtClosing(t *testing.T) {
	h := newHarness(t)
	_, ids := h.voters(1)
	remind := h.Now.Add(time.Hour)
	p := anonymous(chat.VotesChangeable)
	p.RemindAt = &remind
	m := h.poll(h.ada, "Which color?", p)
	h.Now = remind
	_, err := h.polls.Round(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h.Store.Notices()
	_, err = h.vote(h.cyd, m, false, "1")
	if err != nil {
		t.Fatal(err)
	}
	settled := func() []uuid.UUID {
		var out []uuid.UUID
		for _, n := range h.Store.Notices() {
			if g, ok := n.(notify.Gone); ok && g.RequestID == polls.ReminderID(m.ID) {
				out = append(out, g.UserID)
			}
		}
		return slices.SortedFunc(slices.Values(out), uuid.UUID.Compare)
	}
	atVote := settled()
	if len(atVote) != 0 {
		t.Errorf("the vote settled the reminder for %v, want nobody", atVote)
	}
	_, err = h.forms.UpdateInteraction(h.ada, m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	want := slices.SortedFunc(slices.Values([]uuid.UUID{h.bobID, h.cydID, ids[0]}), uuid.UUID.Compare)
	atClosing := settled()
	if !slices.Equal(atClosing, want) {
		t.Errorf("closing settled it for %v, want %v", atClosing, want)
	}
}

// Closing every open anonymous poll, as a rollback does first, seals
// each and audits its voters, and leaves an open-ballot poll alone.
func TestCloseAnonymousClosesEveryOpenAnonymousPoll(t *testing.T) {
	h := newHarness(t)
	first := h.poll(h.ada, "Which color?", anonymous(chat.VotesChangeable))
	second := h.poll(h.ada, "Which day?", anonymous(chat.VotesFinal))
	open := h.poll(h.ada, "Which room?", chat.NewPoll{Options: []string{"A", "B"}})
	for _, m := range []chat.MessageView{first, second, open} {
		_, err := h.vote(h.bob, m, false, "1")
		if err != nil {
			t.Fatal(err)
		}
	}
	n, err := h.polls.CloseAnonymous(t.Context())
	if err != nil || n != 2 {
		t.Fatalf("closed %d, %v; want the two anonymous polls", n, err)
	}
	for _, m := range []chat.MessageView{first, second} {
		_, _, filed, secret := h.Store.ChoicesOf(m.ID)
		v := h.view(h.ada, m)
		if filed != 0 || secret || v.Poll.Linkable || v.ClosedAt == nil {
			t.Errorf("%s: %d filed, secret %v, view %+v; want it sealed and closed", m.ID, filed, secret, v.Poll)
		}
	}
	stays := h.view(h.ada, open)
	if stays.ClosedAt != nil {
		t.Errorf("the open-ballot poll closed")
	}
	audited := h.votersAudited()
	if !slices.Equal(audited, []uuid.UUID{h.bobID, h.bobID}) {
		t.Errorf("audited %v, want bob once per poll", audited)
	}
}

func TestErasureLeavesTheChoiceCountedUnderNoKey(t *testing.T) {
	for name, held := range map[string]bool{"held": true, "not held": false} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			m := h.poll(h.ada, "Which color?", anonymous(chat.VotesChangeable))
			_, err := h.vote(h.bob, m, false, "2")
			if err != nil {
				t.Fatal(err)
			}
			var hold chat.Held
			if held {
				hold = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{h.channel}}}
			}
			d, err := records.New(h.Service, h.Store).PersonalDataOf(t.Context(), h.bobID)
			if err != nil || len(d.Voted) != 1 || d.Voted[0].MessageID != m.ID || len(d.Answers) != 0 {
				t.Fatalf("bob's export: voted %+v, answers %+v, %v", d.Voted, d.Answers, err)
			}
			err = h.Store.ErasePersonal(t.Context(), h.bobID, hold)
			if err != nil {
				t.Fatal(err)
			}
			// A hold keeps the vote under its key, so closing still names
			// bob; else the choice counts under no key.
			voters, counters, filed, _ := h.Store.ChoicesOf(m.ID)
			kept := filed == 1 && counters["2"] == 0 && slices.Contains(voters, h.bobID)
			counted := filed == 0 && counters["2"] == 1 && !slices.Contains(voters, h.bobID)
			if kept != held || counted == held {
				t.Errorf("after the erasure: voters %v, counters %v, %d filed; want the vote kept for a hold, else counted under no key", voters, counters, filed)
			}
		})
	}
}
