// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// harness is a channel of ada (its owner), bob and cyd, with chat's
// forms and polls on the stack.
type harness struct {
	*chattest.Stack
	forms         *forms.Service
	polls         *polls.Service
	ada, bob, cyd context.Context
	bobID, cydID  uuid.UUID
	channel       uuid.UUID
}

func newHarness(t *testing.T, opts ...chat.Option) *harness {
	h := &harness{Stack: chattest.NewStack(t, opts...)}
	h.forms, h.polls = forms.New(h.Service, h.Store), polls.New(h.Service, h.Store)
	h.ada, _ = h.Member()
	h.bob, h.bobID = h.Member()
	h.cyd, h.cydID = h.Member()
	h.channel = h.Channel(h.ada, "plans", chat.KindPublic).ID
	for _, ctx := range []context.Context{h.bob, h.cyd} {
		if _, err := h.Channels.Join(ctx, h.channel); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

// poll posts question with p as ctx.
func (h *harness) poll(ctx context.Context, question string, p chat.NewPoll) chat.MessageView {
	h.T.Helper()
	m, err := h.Messages.Post(ctx, h.channel, chat.NewMessage{Markdown: question, Poll: &p})
	if err != nil {
		h.T.Fatalf("post the poll: %v", err)
	}
	return m
}

// vote votes for the values as ctx.
func (h *harness) vote(ctx context.Context, m chat.MessageView, replace bool, values ...string) (chat.MessageView, error) {
	return h.forms.Answer(ctx, m.ID, chat.Answering{
		Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: values}}, Replace: replace,
	})
}

// counts are the votes of each option as ctx sees them.
func (h *harness) counts(ctx context.Context, m chat.MessageView) []int {
	h.T.Helper()
	v, err := h.Service.Message(ctx, m.ID)
	if err != nil || v.Interaction == nil || v.Interaction.Poll == nil {
		h.T.Fatalf("read the poll: %+v, %v", v.Interaction, err)
	}
	var out []int
	for _, o := range v.Interaction.Poll.Options {
		out = append(out, o.Votes)
	}
	return out
}

func TestAPollIsAFormEveryClientVotesOn(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.ada, "Where do we meet?", chat.NewPoll{Options: []string{"Vienna", "Graz", "Linz"}})
	i := m.Interaction
	if i == nil || !i.PerPerson || i.Poll == nil || i.Poll.Votes != chat.VotesChangeable || i.Poll.Ballot != chat.BallotOpen || !i.Poll.RecordsDecision {
		t.Fatalf("posted %+v", i)
	}
	// The stored form alone, as a client that knows no polls reads it.
	pickers := slices.DeleteFunc(slices.Clone(i.UI.Components), func(c rich.Component) bool { return c.Component != rich.ComponentChoicePicker })
	if len(pickers) != 1 || pickers[0].Name != chat.PollField || pickers[0].Multiple || len(pickers[0].Options) != 3 || pickers[0].Options[1].Label != "Graz" {
		t.Fatalf("form %+v, want one choice of the three options", pickers)
	}
	if err := i.UI.CheckAnswer(chat.PollAction, map[string]rich.FieldValue{chat.PollField: {Selected: []string{"2"}}}); err != nil {
		t.Errorf("a vote is no answer of the form: %v", err)
	}
	h.Store.Events()
	if _, err := h.vote(h.bob, m, false, "1", "2"); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("two choices on a single choice poll: %v", err)
	}
	got, err := h.vote(h.bob, m, false, "2")
	if err != nil || got.Interaction.Poll.Voters != 1 || !slices.Equal(got.Interaction.Poll.Mine, []string{"2"}) {
		t.Fatalf("bob's vote: %+v, %v", got.Interaction, err)
	}
	// A client that knows only forms shows no second answer; one that knows
	// polls offers to change the vote.
	if got.Interaction.CanAnswer || !got.Interaction.Poll.CanChange {
		t.Errorf("after the vote: canAnswer %v, canChange %v; want false, true", got.Interaction.CanAnswer, got.Interaction.Poll.CanChange)
	}
	if _, err := h.vote(h.cyd, m, false, "2"); err != nil {
		t.Fatal(err)
	}
	if c := h.counts(h.ada, m); !slices.Equal(c, []int{0, 2, 0}) {
		t.Errorf("counts %v, want 0 2 0", c)
	}
	// Each vote is an answer like any form's: its event to the
	// conversation, the sender's to hear, and its audit.
	events := h.Store.Events()
	if chattest.CountEvents(events, chat.InteractionAnswered) != 2 {
		t.Errorf("events %v, want two interaction.answered", chattest.Topics(events))
	}
	if n := len(slices.DeleteFunc(h.Audit.Actions(), func(a audit.Action) bool { return a != audit.InteractionAnswered })); n != 2 {
		t.Errorf("audited %d votes, want 2", n)
	}
}

// A question whose first line makes no label (a bidi mark) names the form
// by its options, in no one language, as each reader reads them.
func TestAFormIsNamedByItsOptionsWhenTheQuestionCannot(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.ada, string(rune(0x200e))+"Wo?", chat.NewPoll{Options: []string{"Wien", "Graz"}})
	idx := slices.IndexFunc(m.Interaction.UI.Components, func(c rich.Component) bool { return c.Name == chat.PollField })
	if idx < 0 || m.Interaction.UI.Components[idx].Label != "Wien / Graz" {
		t.Errorf("form %+v, want the choice named by its options", m.Interaction.UI.Components)
	}
}

func TestAChangeableVoteIsReplacedOnlyOnRequest(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.ada, "Lunch?", chat.NewPoll{Options: []string{"Pizza", "Sushi", "Salad"}, Multiple: true})
	if _, err := h.vote(h.bob, m, false, "1", "3"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.vote(h.bob, m, false, "2"); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a second vote without replace: %v, want 409", err)
	}
	h.Store.Events()
	got, err := h.vote(h.bob, m, true, "2")
	if err != nil || !slices.Equal(got.Interaction.Poll.Mine, []string{"2"}) {
		t.Fatalf("replace: %+v, %v", got.Interaction, err)
	}
	if c := h.counts(h.ada, m); !slices.Equal(c, []int{0, 1, 0}) {
		t.Errorf("counts %v, want only the new vote", c)
	}
	if events := h.Store.Events(); chattest.CountEvents(events, chat.InteractionAnswered) != 1 {
		t.Errorf("events %v, want interaction.answered for the new vote", chattest.Topics(events))
	}
	// A first vote with replace is just a vote.
	if _, err := h.vote(h.cyd, m, true, "1"); err != nil {
		t.Errorf("cyd's first vote with replace: %v", err)
	}
}

func TestAFinalVoteAndAFormAreNotReplaced(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.ada, "Ship it?", chat.NewPoll{Options: []string{"Yes", "No"}, Votes: chat.VotesFinal})
	got, err := h.vote(h.bob, m, false, "1")
	if err != nil || got.Interaction.CanAnswer || got.Interaction.Poll.CanChange {
		t.Fatalf("vote: %+v, %v; want no further answer", got.Interaction, err)
	}
	if _, err := h.vote(h.bob, m, true, "2"); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("replace on a final poll: %v, want 409", err)
	}
	if c := h.counts(h.ada, m); !slices.Equal(c, []int{1, 0}) {
		t.Errorf("counts %v, want the first vote", c)
	}
	ui, err := rich.ParseUI([]byte(`{"components":[{"id":"root","component":"Button","label":"OK","action":"ok"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	form, err := h.Messages.Post(h.ada, h.channel, chat.NewMessage{Interaction: &chat.NewInteraction{UI: ui, PerPerson: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.forms.Answer(h.bob, form.ID, chat.Answering{Action: "ok", Replace: true}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("replace on a form: %v, want 409", err)
	}
}

func TestAPollIsHeldToItsRulesAndTheWorkspaces(t *testing.T) {
	rules := chattest.OpenWorkspace(0)
	rules.W.PollOptions = 3
	h := newHarness(t, chat.WithWorkspace(rules))
	in := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = strings.Repeat("o", i+1)
		}
		return out
	}
	past, later, soon := h.Now.Add(-time.Minute), h.Now.Add(time.Hour), h.Now.Add(time.Minute)
	for name, p := range map[string]chat.NewPoll{
		"one option":        {Options: in(1)},
		"more than allowed": {Options: in(4)},
		"an option twice":   {Options: []string{"a", "a"}},
		"a blank option":    {Options: []string{"a", " "}},
		"a line in a label": {Options: []string{"a", "b\nc"}},
		"closing past":      {Options: in(2), ClosesAt: &past},
		"reminding after":   {Options: in(2), ClosesAt: &soon, RemindAt: &later},
		"reminding past":    {Options: in(2), RemindAt: &past},
		"an unknown mode":   {Options: in(2), Votes: "secret"},
		"an unknown ballot": {Options: in(2), Ballot: "sealed"},
	} {
		if _, err := h.Messages.Post(h.ada, h.channel, chat.NewMessage{Markdown: "Which?", Poll: &p}); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
	two := chat.NewPoll{Options: in(2)}
	if _, err := h.Messages.Post(h.ada, h.channel, chat.NewMessage{Poll: &two}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("no question: %v", err)
	}
	ui, err := rich.ParseUI([]byte(`{"components":[{"id":"root","component":"Button","label":"OK","action":"ok"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	withForm := chat.NewMessage{Markdown: "Which?", Poll: &two, Interaction: &chat.NewInteraction{UI: ui}}
	if _, err := h.Messages.Post(h.ada, h.channel, withForm); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a poll with a form: %v", err)
	}
	rules.W.PollCreation = identity.WhoAdmins
	if _, err := h.Messages.Post(h.ada, h.channel, chat.NewMessage{Markdown: "Which?", Poll: &chat.NewPoll{Options: in(3)}}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member where admins create polls: %v, want 403", err)
	}
	admin, _ := h.Person(identity.RoleAdmin)
	if _, err := h.Channels.Join(admin, h.channel); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Messages.Post(admin, h.channel, chat.NewMessage{Markdown: "Which?", Poll: &chat.NewPoll{Options: in(3)}}); err != nil {
		t.Errorf("an admin where admins create polls: %v", err)
	}
	rules.W.PollCreation = identity.WhoEveryone
	three := chat.NewPoll{Options: in(3), ClosesAt: &later, RemindAt: &soon}
	if _, err := h.Messages.Post(h.ada, h.channel, chat.NewMessage{Markdown: "Which?", Poll: &three}); err != nil {
		t.Errorf("three options: %v", err)
	}
}

// A workflow's account posts a poll for the workflow's owner (docs/explanation/workflows.md,
// "Identity"): the workspace's rule on who creates polls is the owner's,
// and only that rule; posting there stays the account's.
func TestAPollPostedForAnOwnerFollowsTheOwnersRight(t *testing.T) {
	rules := chattest.OpenWorkspace(0)
	rules.W.PollCreation = identity.WhoAdmins
	h := newHarness(t, chat.WithWorkspace(rules))
	admin, _ := h.Person(identity.RoleAdmin)
	owner, err := identity.PrincipalFrom(admin)
	if err != nil {
		t.Fatal(err)
	}
	member, err := identity.PrincipalFrom(h.cyd)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Service.MayCreatePolls(admin)
	if err != nil {
		t.Errorf("an admin where admins create polls: %v", err)
	}
	err = h.Service.MayCreatePolls(h.cyd)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member where admins create polls: %v, want 403", err)
	}
	poll := chat.NewMessage{Markdown: "Which?", Poll: &chat.NewPoll{Options: []string{"a", "b"}}}
	_, err = h.Messages.Post(chat.PollsFor(h.bob, owner), h.channel, poll)
	if err != nil {
		t.Errorf("posted for an admin: %v", err)
	}
	poll = chat.NewMessage{Markdown: "Which?", Poll: &chat.NewPoll{Options: []string{"a", "b"}}}
	_, err = h.Messages.Post(chat.PollsFor(h.bob, member), h.channel, poll)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("posted for a member: %v, want 403", err)
	}
	err = h.Service.MayCreatePolls(chat.PollsFor(h.bob, owner))
	if err != nil {
		t.Errorf("checked for an admin: %v", err)
	}
}

func TestTheSenderOrAnOwnerClosesAPollOnce(t *testing.T) {
	h := newHarness(t)
	bobs := h.poll(h.bob, "Retro on Friday?", chat.NewPoll{Options: []string{"Yes", "No"}})
	if _, err := h.forms.UpdateInteraction(h.cyd, bobs.ID, chat.InteractionChange{Close: true}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("cyd closes bob's poll: %v, want 403", err)
	}
	ui, err := rich.ParseUI([]byte(`{"components":[{"id":"root","component":"Button","label":"OK","action":"ok"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.forms.UpdateInteraction(h.bob, bobs.ID, chat.InteractionChange{UI: &ui}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a poll's form replaced: %v, want invalid input", err)
	}
	h.Store.Events()
	// ada owns the channel.
	got, err := h.forms.UpdateInteraction(h.ada, bobs.ID, chat.InteractionChange{Close: true})
	if err != nil || !got.Interaction.Closed() {
		t.Fatalf("the owner closes: %+v, %v", got.Interaction, err)
	}
	if _, err := h.forms.UpdateInteraction(h.bob, bobs.ID, chat.InteractionChange{Close: true}); err != nil {
		t.Fatalf("the sender closes again: %v", err)
	}
	if events := h.Store.Events(); chattest.CountEvents(events, chat.PollClosed) != 1 {
		t.Errorf("events %v, want one poll.closed", chattest.Topics(events))
	}
	if _, err := h.vote(h.cyd, bobs, false, "1"); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a vote after closing: %v, want 409", err)
	}
	if n, err := h.polls.Round(h.ada); err != nil || n != 0 {
		t.Errorf("the round after closing: %d, %v; want nothing to do", n, err)
	}
}

func TestTheRoundClosesAPollAtItsTime(t *testing.T) {
	h := newHarness(t)
	closes := h.Now.Add(time.Hour)
	m := h.poll(h.ada, "Release on Monday?", chat.NewPoll{Options: []string{"Yes", "No"}, ClosesAt: &closes})
	if _, err := h.vote(h.bob, m, false, "1"); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	h.Now = closes
	// Its time came: no vote, whether the round ran or not.
	if _, err := h.vote(h.cyd, m, false, "2"); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a vote at closesAt: %v, want 409", err)
	}
	n, err := h.polls.Round(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("round: %d, %v", n, err)
	}
	events := h.Store.Events()
	closed := slices.IndexFunc(events, func(e chat.Event) bool { return e.Type == chat.PollClosed })
	if closed < 0 || events[closed].MessageID != m.ID || events[closed].Topic != chat.ChannelTopic(h.channel) {
		t.Fatalf("events %v, want poll.closed of the poll to its conversation", chattest.Topics(events))
	}
	if v, err := h.Service.Message(h.bob, m.ID); err != nil || !v.Interaction.Closed() || v.Interaction.CanAnswer || v.Interaction.Poll.CanChange {
		t.Errorf("after the round: %+v, %v", v.Interaction, err)
	}
	if n, err := h.polls.Round(t.Context()); err != nil || n != 0 || chattest.CountEvents(h.Store.Events(), chat.PollClosed) != 0 {
		t.Errorf("a second round: %d, %v; want none", n, err)
	}
}

// A release before polls (0.4) closes a poll as a form only; the round's
// catch-up, not its frequent pass, tells it closed once this release
// runs again.
func TestTheRoundTellsAPollClosedThatAnOlderReleaseClosed(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.ada, "Keep the old name?", chat.NewPoll{Options: []string{"Yes", "No"}})
	i, err := h.Store.InteractionForUpdate(t.Context(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	i.ClosedAt = &h.Now
	if err := h.Store.UpdateInteraction(t.Context(), i); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	if n, err := h.polls.Round(t.Context()); err != nil || n != 0 {
		t.Errorf("the frequent pass: %d, %v; want none", n, err)
	}
	n, err := h.polls.CatchUp(t.Context())
	if err != nil || n != 1 || chattest.CountEvents(h.Store.Events(), chat.PollClosed) != 1 {
		t.Errorf("catch-up: %d, %v; want poll.closed once", n, err)
	}
	if n, err := h.polls.CatchUp(t.Context()); err != nil || n != 0 {
		t.Errorf("a second catch-up: %d, %v; want none", n, err)
	}
}

// One poll the round cannot settle holds up no other: the round names it
// and goes on.
func TestARoundSettlesTheOthersPastOneItCannot(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.ada, "Stand-up at nine?", chat.NewPoll{Options: []string{"Yes", "No"}, ClosesAt: new(h.Now.Add(time.Hour))})
	// A poll of no message, first in the round's order, fails to settle.
	broken := uuid.MustParse("00000000-0000-7000-8000-000000000001")
	if err := h.Store.InsertInteraction(t.Context(), chat.Interaction{MessageID: broken}); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.InsertPoll(t.Context(), chat.Poll{MessageID: broken, ClosesAt: new(h.Now.Add(time.Hour))}); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(2 * time.Hour)
	h.Store.Events()
	n, err := h.polls.Round(t.Context())
	if err == nil || !strings.Contains(err.Error(), broken.String()) {
		t.Errorf("round error %v, want one that names the broken poll", err)
	}
	if n != 1 || chattest.CountEvents(h.Store.Events(), chat.PollClosed) != 1 {
		t.Errorf("round settled %d, want the poll after the broken one closed", n)
	}
	if v, err := h.Service.Message(h.bob, m.ID); err != nil || !v.Interaction.Closed() {
		t.Errorf("the other poll: %+v, %v", v.Interaction, err)
	}
}

// pollReminders are the poll reminders the committed transactions asked
// notify for, as their recipients.
func pollReminders(h *harness) [][]uuid.UUID {
	var out [][]uuid.UUID
	for _, n := range h.Store.Notices() {
		r, ok := n.(notify.Request)
		if !ok || len(r.Recipients) == 0 || r.Recipients[0].Source != polls.SourcePoll {
			continue
		}
		var ids []uuid.UUID
		for _, rc := range r.Recipients {
			ids = append(ids, rc.UserID)
		}
		out = append(out, ids)
	}
	return out
}

func TestTheReminderReachesThoseWhoHaveNotVotedOnce(t *testing.T) {
	h := newHarness(t)
	remind := h.Now.Add(time.Hour)
	m := h.poll(h.ada, "Offsite in May?", chat.NewPoll{Options: []string{"Yes", "No"}, RemindAt: &remind})
	if _, err := h.vote(h.bob, m, false, "1"); err != nil {
		t.Fatal(err)
	}
	h.Store.Notices()
	if n, err := h.polls.Round(t.Context()); err != nil || n != 0 || len(pollReminders(h)) != 0 {
		t.Fatalf("before remindAt: %d, %v", n, err)
	}
	h.Now = remind
	if n, err := h.polls.Round(t.Context()); err != nil || n != 1 {
		t.Fatalf("round: %d, %v", n, err)
	}
	// Not ada, who asks, nor bob, who voted.
	if got := pollReminders(h); len(got) != 1 || !slices.Equal(got[0], []uuid.UUID{h.cydID}) {
		t.Errorf("reminders %v, want cyd once", got)
	}
	h.Now = remind.Add(time.Hour)
	if _, err := h.polls.Round(t.Context()); err != nil || len(pollReminders(h)) != 0 {
		t.Errorf("a second round reminded again: %v", err)
	}
}

// The reminder waits only while there is a vote to give: it is settled
// for each who votes, and for the rest when the poll closes.
func TestAReminderIsSettledByTheVoteOrTheClosing(t *testing.T) {
	h := newHarness(t)
	dan, danID := h.Member()
	if _, err := h.Channels.Join(dan, h.channel); err != nil {
		t.Fatal(err)
	}
	remind := h.Now.Add(time.Hour)
	m := h.poll(h.ada, "Offsite in May?", chat.NewPoll{Options: []string{"Yes", "No"}, RemindAt: &remind})
	h.Now = remind
	if _, err := h.polls.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.Store.Notices()
	if _, err := h.vote(h.cyd, m, false, "1"); err != nil {
		t.Fatal(err)
	}
	reminder := polls.ReminderID(m.ID)
	gone := func(step string, ids ...uuid.UUID) {
		t.Helper()
		var got []uuid.UUID
		for _, n := range h.Store.Notices() {
			if g, ok := n.(notify.Gone); ok && g.RequestID == reminder && g.ChannelID == h.channel {
				got = append(got, g.UserID)
			}
		}
		slices.SortFunc(got, uuid.UUID.Compare)
		slices.SortFunc(ids, uuid.UUID.Compare)
		if !slices.Equal(got, ids) {
			t.Errorf("%s: settled for %v, want %v", step, got, ids)
		}
	}
	gone("cyd votes", h.cydID)
	if _, err := h.forms.UpdateInteraction(h.ada, m.ID, chat.InteractionChange{Close: true}); err != nil {
		t.Fatal(err)
	}
	// Not ada, who asked and was never reminded.
	gone("ada closes", h.bobID, danID)
}

func TestALargeConversationGetsNoReminder(t *testing.T) {
	h := newHarness(t)
	for range chat.LargeFrom {
		ctx, _ := h.Member()
		if _, err := h.Channels.Join(ctx, h.channel); err != nil {
			t.Fatal(err)
		}
	}
	remind := h.Now.Add(time.Hour)
	h.poll(h.ada, "Holiday party?", chat.NewPoll{Options: []string{"Yes", "No"}, RemindAt: &remind})
	h.Store.Notices()
	h.Now = remind
	_, err := h.polls.Round(t.Context())
	if got := pollReminders(h); err != nil || len(got) != 0 {
		t.Errorf("reminders %v, %v; want none in a large conversation", got, err)
	}
}

func TestAHoldKeepsEveryReplacedVoteWithItsTime(t *testing.T) {
	h := newHarness(t)
	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{h.channel}}
	h.Holds.Now = chat.Held{hold}
	m := h.poll(h.ada, "Which vendor?", chat.NewPoll{Options: []string{"A", "B", "C"}})
	first := h.Now
	if _, err := h.vote(h.bob, m, false, "1"); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Minute)
	second := h.Now
	if _, err := h.vote(h.bob, m, true, "2"); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Minute)
	if _, err := h.vote(h.bob, m, true, "3"); err != nil {
		t.Fatal(err)
	}
	if c := h.counts(h.ada, m); !slices.Equal(c, []int{0, 0, 1}) {
		t.Errorf("the chat counts %v, want only the current vote", c)
	}
	held := records.New(h.Service, h.Store)
	var answers []chat.InteractionAnswer
	for hm, err := range held.HeldMessages(t.Context(), hold, h.channel, uuid.UUID{}) {
		if err != nil {
			t.Fatal(err)
		}
		if hm.ID == m.ID {
			answers = hm.Answers
		}
	}
	type vote struct {
		choice             string
		answered, replaced time.Time
	}
	var got []vote
	for _, a := range answers {
		got = append(got, vote{a.Values[chat.PollField].Selected[0], a.AnsweredAt, a.ReplacedAt})
	}
	want := []vote{{"1", first, second}, {"2", second, h.Now}, {"3", h.Now, time.Time{}}}
	if !slices.Equal(got, want) {
		t.Errorf("the hold has %+v, want %+v", got, want)
	}
}

func TestWithoutAHoldAReplacedVoteIsGone(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.ada, "Which vendor?", chat.NewPoll{Options: []string{"A", "B"}})
	if _, err := h.vote(h.bob, m, false, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.vote(h.bob, m, true, "2"); err != nil {
		t.Fatal(err)
	}
	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{h.channel}}
	h.Holds.Now = chat.Held{hold}
	for hm, err := range records.New(h.Service, h.Store).HeldMessages(t.Context(), hold, h.channel, uuid.UUID{}) {
		if err != nil {
			t.Fatal(err)
		}
		if hm.ID == m.ID && len(hm.Answers) != 1 {
			t.Errorf("answers %+v, want the current vote only", hm.Answers)
		}
	}
}

func TestOpenBallotsAreReadByEveryReader(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.ada, "Team name?", chat.NewPoll{Options: []string{"Owls", "Foxes"}})
	if _, err := h.vote(h.bob, m, false, "2"); err != nil {
		t.Fatal(err)
	}
	page, err := h.forms.InteractionAnswers(h.cyd, m.ID, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 1 || page.Items[0].UserID != h.bobID {
		t.Errorf("cyd lists the votes: %+v, %v", page, err)
	}
}
