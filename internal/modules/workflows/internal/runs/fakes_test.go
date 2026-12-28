// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// Readable answers whether a person is a member of the channel.
func (c *fakeChat) Readable(_ context.Context, userID, channelID uuid.UUID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.members[channelID][userID]; !member {
		return chat.ErrNotFound
	}
	return nil
}

func (c *fakeChat) MemberIDs(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Collect(maps.Keys(c.members[channelID])), nil
}

func (c *fakeChat) Deletions(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deletions++
	out := map[uuid.UUID]bool{}
	for _, id := range ids {
		if m, ok := c.messages[id]; ok {
			out[id] = m.Deleted()
		}
	}
	return out, nil
}

// remove takes a message away as retention does, or leaves it deleted as
// a person does.
func (c *fakeChat) remove(id uuid.UUID, byPerson bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.messages[id]
	delete(c.messages, id)
	if byPerson {
		at := c.now()
		m.DeletedAt = &at
		c.messages[id] = m
	}
}

// reply is a member's reply in the channel to the message root.
func (w *world) reply(root uuid.UUID, text string) uuid.UUID {
	id := w.chat.message(w.channel, w.member, text, identity.KindPerson)
	w.chat.mu.Lock()
	defer w.chat.mu.Unlock()
	m := w.chat.messages[id]
	m.ThreadRootID = root
	w.chat.messages[id] = m
	return id
}

// fakeReminders keeps the reminders the steps set, by id, with who set
// each: a second one of an id is the first.
type fakeReminders struct {
	mu    sync.Mutex
	set   map[uuid.UUID]reminders.Reminder
	calls int
}

func (f *fakeReminders) RemindFromWorkflow(ctx context.Context, person uuid.UUID, in reminders.NewReminder) (reminders.Reminder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return reminders.Reminder{}, err
	}
	if r, ok := f.set[in.ID]; ok {
		return r, nil
	}
	if f.set == nil {
		f.set = map[uuid.UUID]reminders.Reminder{}
	}
	r := reminders.Reminder{ID: in.ID, UserID: person, MessageID: in.MessageID, Text: in.Text, RemindAt: in.RemindAt, SetBy: p.UserID}
	f.set[in.ID] = r
	return r, nil
}

func (f *fakeReminders) all() []reminders.Reminder {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]reminders.Reminder, 0, len(f.set))
	for _, r := range f.set {
		out = append(out, r)
	}
	return out
}

// onStore runs the world's workflows on store from now on.
func (w *world) onStore(store workflows.Store) {
	w.runs = engineOn(runs.Ports{
		Store: store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit, Reminders: w.reminders, Record: w.record,
		Now: func() time.Time { return w.now },
	})
}

// movesLost is a store whose next moves fail after the step acted, as a
// connection lost before the commit: River runs the job again.
type movesLost struct {
	*workflowstest.Store
	fails int
}

func (s *movesLost) MoveRun(ctx context.Context, next, from workflows.Run, steps []workflows.StepRun, ev workflows.RunEvent) error {
	if s.fails > 0 {
		s.fails--
		return errors.New("connection lost")
	}
	return s.Store.MoveRun(ctx, next, from, steps, ev)
}

// workAgain runs the enqueued jobs as work does, and each job that failed
// again a minute later, as River retries it.
func (w *world) workAgain() {
	w.t.Helper()
	for range 100 {
		ids := w.store.Enqueued()
		if len(ids) == 0 {
			return
		}
		for _, id := range ids {
			err := w.runs.Advance(context.Background(), id)
			for try := 0; err != nil; try++ {
				if try == 5 {
					w.t.Fatalf("advance %v: %v", id, err)
				}
				w.now = w.now.Add(time.Minute) // River retries after a backoff
				err = w.runs.Advance(context.Background(), id)
			}
		}
	}
	w.t.Fatal("jobs keep coming")
}

// fakeRecord keeps the entries the steps propose, by id: a second one of
// an id is the first. Only a member of the channel proposes, and a
// decision names no owner, as the memory module holds. Its channels act:
// an entry is in effect unless the proposal says propose; proposals are
// the proposals it was handed. A proposal a person rejected stays
// rejected: proposed again under its id it comes back marked so, not
// stored. proposed, when set, runs after each proposal, as a person
// acting at once would.
type fakeRecord struct {
	chat      *fakeChat
	mu        sync.Mutex
	entries   map[uuid.UUID]memory.Entry
	rejected  map[uuid.UUID]bool
	proposals []memory.Proposal
	proposed  func(memory.Entry)
}

func (f *fakeRecord) Propose(ctx context.Context, in memory.Proposal) ([]memory.Entry, error) {
	if _, err := f.chat.Channel(ctx, in.ChannelID); err != nil {
		return nil, err
	}
	out, err := f.store(ctx, in)
	if err == nil && f.proposed != nil {
		f.proposed(out[0])
	}
	return out, err
}

func (f *fakeRecord) store(ctx context.Context, in memory.Proposal) ([]memory.Entry, error) {
	p, _ := identity.PrincipalFrom(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.entries == nil {
		f.entries = map[uuid.UUID]memory.Entry{}
	}
	f.proposals = append(f.proposals, in)
	out := make([]memory.Entry, 0, len(in.Entries))
	for _, n := range in.Entries {
		if n.Kind == memory.KindDecision && n.OwnerID != (uuid.UUID{}) {
			return nil, memory.ErrInvalidInput
		}
		e, ok := f.entries[n.ID]
		if !ok {
			e = memory.Entry{
				ID: n.ID, ChannelID: in.ChannelID, Kind: n.Kind, State: memory.StateProposed, Text: n.Text, MessageID: n.MessageID,
				OwnerID: n.OwnerID, ProposedBy: p.UserID, RequestedBy: in.For, Acting: !in.Propose,
				By: memory.By{Kind: memory.ByWorkflow, RunID: in.WorkflowRunID}, Rejected: f.rejected[n.ID],
			}
			if !e.Rejected {
				f.entries[n.ID] = e
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// Decided is what became of a run's proposal: confirmed, rejected, or
// still open, also once it went without a decision; another run's entry
// is a conflict, as the memory module holds.
func (f *fakeRecord) Decided(_ context.Context, id, workflowRunID uuid.UUID) (memory.Decision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch e, ok := f.entries[id]; {
	case ok && e.By.RunID != workflowRunID:
		return memory.DecisionOpen, memory.ErrConflict
	case f.rejected[id]:
		return memory.DecisionRejected, nil
	case f.entries[id].State == memory.StateConfirmed:
		return memory.DecisionAccepted, nil
	}
	return memory.DecisionOpen, nil
}

// decide has a person confirm the entry, or reject it, which removes it
// and keeps that it was rejected.
func (f *fakeRecord) decide(id uuid.UUID, accept bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !accept {
		delete(f.entries, id)
		if f.rejected == nil {
			f.rejected = map[uuid.UUID]bool{}
		}
		f.rejected[id] = true
		return
	}
	e := f.entries[id]
	e.State = memory.StateConfirmed
	f.entries[id] = e
}

// last is the proposal the record was handed last.
func (f *fakeRecord) last() memory.Proposal {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.proposals[len(f.proposals)-1]
}

// Messages lists a channel's messages older than before, newest first, as
// history does; the caller must be a member.
func (c *fakeChat) Messages(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.members[channelID][c.caller(ctx)]; !member {
		return chat.Page[chat.MessageView]{}, chat.ErrNotFound
	}
	var out []chat.MessageView
	for _, m := range c.messages {
		if m.ChannelID == channelID && m.ThreadRootID == (uuid.UUID{}) && m.ID.Compare(before) < 0 {
			m.Markdown = c.bodies[m.ID]
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b chat.MessageView) int { return b.ID.Compare(a.ID) })
	return chat.Page[chat.MessageView]{Items: out[:min(limit, len(out))]}, nil
}

// Replies lists a thread's replies older than before, newest first.
func (c *fakeChat) Replies(ctx context.Context, rootID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	c.mu.Lock()
	root, ok := c.messages[rootID]
	c.mu.Unlock()
	if !ok {
		return chat.Page[chat.MessageView]{}, chat.ErrNotFound
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.members[root.ChannelID][c.caller(ctx)]; !member {
		return chat.Page[chat.MessageView]{}, chat.ErrNotFound
	}
	var out []chat.MessageView
	for _, m := range c.messages {
		if m.ThreadRootID == rootID && m.ID != rootID && m.ID.Compare(before) < 0 {
			m.Markdown = c.bodies[m.ID]
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b chat.MessageView) int { return b.ID.Compare(a.ID) })
	return chat.Page[chat.MessageView]{Items: out[:min(limit, len(out))]}, nil
}

func (f *fakeRecord) all() []memory.Entry {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]memory.Entry, 0, len(f.entries))
	for _, e := range f.entries {
		out = append(out, e)
	}
	return out
}

// fakeAsk is a message's buttons: who sent it, who may answer, whether
// each answers or the first, the answers, and whether it is closed.
type fakeAsk struct {
	sender  uuid.UUID
	ui      chat.NewInteraction
	answers []chat.InteractionAnswer
	closed  bool
	// closedAt is when, for closed.
	closedAt time.Time
}

// view is the buttons as a reader sees them.
func (a *fakeAsk) view() *chat.InteractionView {
	v := &chat.InteractionView{Answers: chat.AnswerSummary{Count: len(a.answers)}}
	if a.closed {
		v.ClosedAt = new(a.closedAt)
	}
	return v
}

// ask keeps a posted message's buttons; the caller holds c.mu.
func (c *fakeChat) ask(id, sender uuid.UUID, ui chat.NewInteraction) {
	if c.asks == nil {
		c.asks = map[uuid.UUID]*fakeAsk{}
	}
	c.asks[id] = &fakeAsk{sender: sender, ui: ui}
}

func (c *fakeChat) InteractionAnswers(ctx context.Context, messageID, after uuid.UUID, limit int) (chat.Page[chat.InteractionAnswer], error) {
	c.mu.Lock()
	a, ok := c.asks[messageID]
	if !ok || a.sender != c.caller(ctx) {
		c.mu.Unlock()
		return chat.Page[chat.InteractionAnswer]{}, chat.ErrForbidden
	}
	listing := c.listing
	c.listing = nil
	items := slices.DeleteFunc(slices.Clone(a.answers), func(ans chat.InteractionAnswer) bool { return ans.UserID.Compare(after) <= 0 })
	slices.SortFunc(items, func(x, y chat.InteractionAnswer) int { return x.UserID.Compare(y.UserID) })
	page := chat.Page[chat.InteractionAnswer]{Items: items[:min(limit, len(items))]}
	c.mu.Unlock()
	// An answer that comes now is not in the page the sender read.
	if listing != nil {
		listing(messageID)
	}
	return page, nil
}

func (c *fakeChat) UpdateInteraction(ctx context.Context, messageID uuid.UUID, change chat.InteractionChange) (chat.MessageView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.updateFails[messageID]; err != nil {
		return chat.MessageView{}, err
	}
	if p, ok := c.polls[messageID]; ok {
		return c.closePoll(ctx, messageID, p, change)
	}
	a, ok := c.asks[messageID]
	if !ok || a.sender != c.caller(ctx) || !c.senderReads(messageID) {
		return chat.MessageView{}, chat.ErrForbidden
	}
	if change.Close && !a.closed {
		a.closed, a.closedAt = true, c.now()
	}
	return c.messages[messageID], nil
}

// senderReads reports whether who sent the message is still a member, as
// chat asks of whoever changes or closes it; the caller holds c.mu.
func (c *fakeChat) senderReads(messageID uuid.UUID) bool {
	m := c.messages[messageID]
	_, member := c.members[m.ChannelID][m.AuthorID]
	return member
}

// answer answers a message's buttons as a person, as chat holds it: only
// one of the people it names, if any, once, while open; the first closes it unless
// each answers. It returns whether chat took the answer.
func (c *fakeChat) answer(messageID, person uuid.UUID, action string, at time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.asks[messageID]
	if !ok || a.closed || len(a.ui.People) > 0 && !slices.Contains(a.ui.People, person) {
		return false
	}
	for _, ans := range a.answers {
		if ans.UserID == person {
			return false
		}
	}
	a.answers = append(a.answers, chat.InteractionAnswer{MessageID: messageID, UserID: person, Action: action, AnsweredAt: at})
	a.closed = !a.ui.PerPerson
	return true
}

// askOf is the buttons of a message.
func (c *fakeChat) askOf(messageID uuid.UUID) fakeAsk {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a, ok := c.asks[messageID]; ok {
		return *a
	}
	return fakeAsk{}
}
