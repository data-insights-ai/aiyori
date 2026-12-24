// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// fakePoll is a message's poll as chat keeps it: who sent it, what it was
// posted with, the votes of each option's value (its position from 1),
// how many voted, and when it closed.
type fakePoll struct {
	sender uuid.UUID
	in     chat.NewPoll
	votes  map[string]int
	voters int
	closed *time.Time
}

// poll keeps a posted message's poll; the caller holds c.mu.
func (c *fakeChat) poll(id, sender uuid.UUID, in chat.NewPoll) {
	if c.polls == nil {
		c.polls = map[uuid.UUID]*fakePoll{}
	}
	c.polls[id] = &fakePoll{sender: sender, in: in, votes: map[string]int{}}
}

// MayCreatePolls holds the poll creator of ctx (chat.PollsFor) to the
// workspace's rule, as chat does: with adminPolls only admins create
// polls. It answers workflows.Chat, which checks a writer's poll steps,
// and the fake's posting of a poll.
func (c *fakeChat) MayCreatePolls(ctx context.Context) error {
	c.mu.Lock()
	rules := identity.Workspace{}
	if c.adminPolls {
		rules.PollCreation = identity.WhoAdmins
	}
	c.mu.Unlock()
	return chat.MayCreatePolls(ctx, rules)
}

// preparePoll checks a poll as chat's polls.Prepare does, before the post
// looks for its id: the rule on who creates polls, 2 to 20 options, and
// times still to come.
func (c *fakeChat) preparePoll(ctx context.Context, p *chat.NewPoll) error {
	if p == nil {
		return nil
	}
	if err := c.MayCreatePolls(ctx); err != nil {
		return err
	}
	now := c.now()
	switch {
	case len(p.Options) < 2 || len(p.Options) > identity.MaxPollOptions:
		return chat.ErrInvalidInput
	case p.ClosesAt != nil && !p.ClosesAt.After(now), p.RemindAt != nil && !p.RemindAt.After(now):
		return chat.ErrInvalidInput
	}
	return nil
}

// view is the poll as a reader of its message sees it, with its counts.
func (p *fakePoll) view(id uuid.UUID) *chat.InteractionView {
	// The step posts with the default ballot, open, as chat sets it.
	v := &chat.PollView{MessageID: id, Multiple: p.in.Multiple, Ballot: chat.BallotOpen, ClosesAt: p.in.ClosesAt, ClosedAt: p.closed, Voters: p.voters}
	for i, o := range p.in.Options {
		value := strconv.Itoa(i + 1)
		v.Options = append(v.Options, chat.PollOption{Value: value, Label: o, Votes: p.votes[value]})
	}
	return &chat.InteractionView{MessageID: id, ClosedAt: p.closed, Poll: v}
}

// closePoll closes a poll for its sender, as chat does, once; the caller
// holds c.mu.
func (c *fakeChat) closePoll(ctx context.Context, id uuid.UUID, p *fakePoll, change chat.InteractionChange) (chat.MessageView, error) {
	if p.sender != c.caller(ctx) {
		return chat.MessageView{}, chat.ErrForbidden
	}
	if change.Close && p.closed == nil {
		p.closed = new(time.Unix(0, 0))
	}
	m := c.messages[id]
	m.Interaction = p.view(id)
	return m, nil
}

// vote has a person vote for the options at their positions from 1.
func (c *fakeChat) vote(id uuid.UUID, positions ...int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.polls[id]
	for _, n := range positions {
		p.votes[strconv.Itoa(n)]++
	}
	p.voters++
}

// closedByPerson closes a poll as its channel's owner does.
func (c *fakeChat) closedByPerson(id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.polls[id].closed = new(time.Unix(0, 0))
}

// PollOf is the poll of a message.
func (c *fakeChat) PollOf(id uuid.UUID) fakePoll {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.polls[id]; ok {
		return *p
	}
	return fakePoll{}
}

// pollThen is a poll of three options and a post of its results.
const pollThen = `{"trigger":{"kind":"command","command":"lunch"},"steps":[
  {"id":"p","kind":"poll","question":"Where do we eat?","options":["Pizza","Sushi","Tacos"],"deadlineMinutes":120},
  {"id":"say","kind":"post","text":"{{steps.p.winner}}; tie {{steps.p.tie}}; {{steps.p.voters}} voted; {{steps.p.counts}}"}]}`

// pollClosed tells the engine that the poll of msg closed, as chat's
// poll.closed does, and works the jobs.
func (w *world) pollClosed(msg uuid.UUID) {
	w.t.Helper()
	if err := w.runs.PollClosed(context.Background(), w.channel, msg); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}

// A poll step posts its question with the options as the workflow's
// account and waits without a process; a wake before the poll closed
// keeps it waiting. Once a person closed it, poll.closed wakes the run,
// which reads the counts from chat and goes on with the winner.
func TestAPollStepWaitsUntilThePollClosed(t *testing.T) {
	w := newWorld(t)
	start := w.now
	run, msg := w.startAsk(pollThen)
	poll := w.chat.PollOf(msg)
	wf := w.run(run)
	if poll.sender == w.owner || poll.sender == (uuid.UUID{}) || !slices.Equal(poll.in.Options, []string{"Pizza", "Sushi", "Tacos"}) {
		t.Fatalf("poll %+v; want the three options, sent by the workflow's account", poll)
	}
	if poll.in.ClosesAt == nil || !poll.in.ClosesAt.Equal(start.Add(2*time.Hour)) || !wf.WaitUntil.Equal(start.Add(2*time.Hour)) {
		t.Errorf("poll closes at %v, run waits until %v; want both at the deadline", poll.in.ClosesAt, wf.WaitUntil)
	}
	if posts := w.chat.posted(); posts[0].text != "Where do we eat?" {
		t.Errorf("question %q", posts[0].text)
	}
	w.chat.vote(msg, 1)
	w.chat.vote(msg, 1)
	w.chat.vote(msg, 2)
	w.pollClosed(msg)
	if d := w.run(run); d.State != workflows.RunWaiting {
		t.Fatalf("woken while open: run %s %s; want it waiting", d.State, d.Error)
	}
	w.chat.closedByPerson(msg)
	w.pollClosed(msg)
	posts := w.chat.posted()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(posts) != 2 {
		t.Fatalf("run %s %s, posts %+v; want it on after the poll", d.State, d.Error, posts)
	}
	if want := "Pizza; tie false; 3 voted; Pizza 2, Sushi 1, Tacos 0"; posts[1].text != want {
		t.Errorf("text %q, want %q", posts[1].text, want)
	}
	if n := w.audit.count(audit.WorkflowStepActed); n != 2 {
		t.Errorf("audited %d times; want the poll step and the post once each", n)
	}
	if d := w.run(run); d.Steps[0].MessageID() != msg {
		t.Errorf("the poll step links %v; want its message", d.Steps[0].MessageID())
	}
}

// Options that share the most votes are a tie: no winner, and tie true;
// a condition reads it.
func TestAPollStepGivesATie(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startAsk(`{"trigger":{"kind":"command","command":"lunch"},"steps":[
	  {"id":"p","kind":"poll","question":"Where do we eat?","options":["Pizza","Sushi","Tacos"],"multiple":true},
	  {"id":"c","kind":"condition","comparisons":[{"value":"{{steps.p.tie}}","op":"equals","operand":"true"}],
	   "then":[{"id":"again","kind":"post","text":"A tie: {{steps.p.options}}"}],
	   "otherwise":[{"id":"won","kind":"post","text":"{{steps.p.winner}}"}]}]}`)
	if !w.chat.PollOf(msg).in.Multiple {
		t.Error("the poll is not multiple choice")
	}
	w.chat.vote(msg, 1, 2)
	w.chat.vote(msg, 2, 1, 3)
	w.chat.closedByPerson(msg)
	w.pollClosed(msg)
	posts := w.chat.posted()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(posts) != 2 {
		t.Fatalf("run %s %s, posts %+v", d.State, d.Error, posts)
	}
	if want := "A tie: Pizza, Sushi, Tacos"; posts[1].text != want {
		t.Errorf("text %q, want %q", posts[1].text, want)
	}
	if d := w.run(run); d.Data["steps.p.winner"] != "" {
		t.Errorf("winner %q on a tie", d.Data["steps.p.winner"])
	}
}

// At its deadline the round wakes the step, which closes the poll itself
// when chat's poll round has not yet, as its sender, and goes on with
// the counts at closing; with no vote there is neither winner nor tie.
func TestAPollStepClosesThePollAtItsDeadline(t *testing.T) {
	w := newWorld(t)
	start := w.now
	run, msg := w.startAsk(pollThen)
	w.now = start.Add(2 * time.Hour)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.work()
	if w.chat.PollOf(msg).closed == nil {
		t.Error("the poll stays open past the step's deadline")
	}
	posts := w.chat.posted()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(posts) != 2 {
		t.Fatalf("run %s %s, posts %+v", d.State, d.Error, posts)
	}
	if want := "; tie false; 0 voted; Pizza 0, Sushi 0, Tacos 0"; posts[1].text != want {
		t.Errorf("text %q, want %q", posts[1].text, want)
	}
}

// A poll posted before only admins created polls goes on to its close:
// woken, the step reads its message and posts nothing again, so the new
// rule does not fail it.
func TestAPollStepGoesOnWhenTheRulesChangeMidPoll(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startAsk(pollThen)
	w.chat.mu.Lock()
	w.chat.adminPolls = true
	w.chat.mu.Unlock()
	w.chat.vote(msg, 2)
	w.chat.closedByPerson(msg)
	w.pollClosed(msg)
	posts := w.chat.posted()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(posts) != 2 {
		t.Fatalf("run %s %s, posts %+v; want it on after the poll", d.State, d.Error, posts)
	}
	if want := "Sushi; tie false; 1 voted; Pizza 0, Sushi 1, Tacos 0"; posts[1].text != want {
		t.Errorf("text %q, want %q", posts[1].text, want)
	}
}

// Where only admins create polls, the workflow's account, no admin, posts
// the poll of an owner who is one: the owner's rights decide (docs/explanation/workflows.md,
// "Identity"); for an owner who is no admin the step fails, posting
// nothing. A workspace workflow has no owner, and only admins write one.
func TestAPollStepPostsWhereItsOwnerMayCreatePolls(t *testing.T) {
	for name, c := range map[string]struct{ admin, workspace bool }{"an admin": {admin: true}, "a member": {}, "a workspace workflow": {workspace: true}} {
		t.Run(name, func(t *testing.T) {
			may := c.admin || c.workspace
			w := newWorld(t)
			create := w.create
			if c.workspace {
				create = w.workspace
			}
			wf := create(pollThen)
			w.accounts.mu.Lock()
			w.accounts.admins = map[uuid.UUID]bool{w.owner: c.admin}
			w.accounts.mu.Unlock()
			w.chat.mu.Lock()
			w.chat.adminPolls = true
			w.chat.mu.Unlock()
			started, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, "")
			if err != nil {
				t.Fatal(err)
			}
			w.work()
			d, posts := w.run(started.ID), w.chat.posted()
			switch {
			case may && (d.State != workflows.RunWaiting || len(posts) != 1 || w.chat.PollOf(posts[0].id).sender == w.owner):
				t.Errorf("run %s %s, posts %+v; want the account's poll, waiting", d.State, d.Error, posts)
			case !may && (d.State != workflows.RunFailed || d.Error != workflows.ErrorStepFailed || len(posts) != 0):
				t.Errorf("run %s %s, posts %+v; want the step failed, nothing posted", d.State, d.Error, posts)
			}
		})
	}
}

// deleted deletes a message as its author or an owner does: it stays,
// marked deleted, without its poll.
func (c *fakeChat) deleted(id uuid.UUID, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.messages[id]
	m.DeletedAt = &at
	c.messages[id] = m
	delete(c.polls, id)
}

// A poll whose message someone deleted wakes its step (chat's
// message.deleted), which ends with deleted true and no winner, posting
// nothing again; a later step reads it.
func TestADeletedPollEndsItsStep(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startAsk(pollThen)
	w.chat.deleted(msg, w.now)
	err := w.runs.MessageDeleted(context.Background(), msg)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	d := w.run(run)
	if d.State != workflows.RunSucceeded || len(posts) != 2 || d.Data["steps.p.deleted"] != "true" || d.Data["steps.p.winner"] != "" {
		t.Fatalf("run %s %s, data %v, posts %+v; want it on, the poll deleted", d.State, d.Error, d.Data, posts)
	}
	// A message of no poll step wakes nothing.
	err = w.runs.MessageDeleted(context.Background(), uuid.NewV7())
	if err != nil {
		t.Error(err)
	}
}

// A deleted message wakes only a poll step: an ask whose question someone
// deleted waits on for its deadline, as before.
func TestADeletedMessageOfAnotherStepWakesNothing(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startAsk(askThen(`"{{trigger.person}}"`, ""))
	w.chat.deleted(msg, w.now)
	err := w.runs.MessageDeleted(context.Background(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if ids := w.store.Enqueued(); len(ids) != 0 {
		t.Errorf("enqueued %v; want the ask left waiting", ids)
	}
	if d := w.run(run); d.State != workflows.RunWaiting {
		t.Errorf("run %s %s; want it waiting", d.State, d.Error)
	}
}

// A job that runs again after its move failed posts the same poll: the
// message's id is the step's effect id, and chat is idempotent on it.
func TestAPollStepThatRunsTwicePostsOnePoll(t *testing.T) {
	w := newWorld(t)
	lost := &movesLost{Store: w.store, fails: 1}
	w.onStore(lost)
	wf := w.create(pollThen)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.workAgain()
	posts := w.chat.posted()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(posts) != 1 || len(w.chat.polls) != 1 {
		t.Errorf("run %s %s, posts %+v; want one poll, waiting", d.State, d.Error, posts)
	}
}
