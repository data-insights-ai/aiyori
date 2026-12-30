// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wake

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Request opens the answer of a wake: its reply's id, the assistant,
// the person it is for, and where it answers. Asked is how the run that
// set it was asked (a mention or a direct conversation), which keeps its
// scopes and its payer; a task is the person's own (AskedByDirect); an
// event rule's run is AskedByEventRule, paid by the channel side; a
// workflow's assistant step AskedByWorkflow, for the workflow's owner
// (For) and paid by the channel side.
// MessageID is the message an event rule matched, zero for any other.
type Request struct {
	ReplyID      uuid.UUID
	AssistantID  uuid.UUID
	For          uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	MessageID    uuid.UUID
	// KeyID is the API key the person asked with, which the run keeps
	// (chat.AnswerJob.KeyID); zero for a browser session.
	KeyID uuid.UUID
	// Person is For as the caller rebuilt them (identity.Service.PrincipalOf
	// with KeyID): their key's scopes and channel limit bound what an
	// assistant that is no member reads for them. Unset, a wake with a key
	// reads ids alone.
	Person identity.Principal
	Asked  chat.Asking
	Wake   wakes.Wake
	// Command is the command a workflow's wake comes from, if one.
	Command *chat.Command
}

// WakeAssistant opens a queued answer of an assistant where r says and
// enqueues its job, in one transaction, without a message that asked: a
// follow-up the assistant set, a person's task, an event rule, a
// meeting's transcript to summarize, or a workflow's assistant step. It
// is no request of a person: the assistant module's tasks and event rules
// (internal/modules/assistant/internal/tasks and rules), the meetings
// module's transcript import and the workflows module's runs call it. It checks no membership and no account: the
// answerer finds that the assistant was disabled or may no longer write
// there and closes the answer with that problem, so the thread says why
// the follow-up failed. A reply id that is already this assistant's
// message was opened by an earlier or an overlapping attempt, and
// nothing more happens; so does an event rule's run on a message the
// assistant answers already (its mention, or another rule): a message
// asks each assistant once. No
// person asked an event rule's run, so the assistant itself is its
// requester and nobody but the thread hears of it. ErrNotFound for a
// channel or a thread that is gone, ErrArchived for an archived channel,
// ErrNotPoster for an announcement channel the assistant is no poster of
// (no answer opens that it could not write).
func (s *Service) WakeAssistant(ctx context.Context, r Request) error {
	if err := r.check(); err != nil {
		return err
	}
	if err := s.checkUnowned(ctx, r); err != nil {
		return err
	}
	c, err := s.store.ChannelByID(ctx, r.ChannelID)
	if err != nil {
		return err
	}
	if c.Archived() {
		return chat.ErrArchived
	}
	if err := s.k.AssistantPosts(ctx, c, r.AssistantID); err != nil {
		return err
	}
	if r.ThreadRootID != (uuid.UUID{}) {
		root, err := s.store.MessageByID(ctx, r.ThreadRootID)
		if err != nil || root.ChannelID != c.ID || root.Deleted() {
			return chat.ErrNotFound
		}
	}
	err = s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		if m, err := tx.MessageByID(ctx, r.ReplyID); err == nil {
			if m.AuthorID != r.AssistantID {
				return chat.ErrIDTaken
			}
			return nil
		} else if !errors.Is(err, chat.ErrNotFound) {
			return err
		}
		return Open(ctx, s.k, tx, events, c, r, s.k.Now())
	})
	if errors.Is(err, chat.ErrAnsweredOnce) && r.Asked == chat.AskedByEventRule {
		return nil
	}
	return s.openedMeanwhile(ctx, r, err)
}

// openedMeanwhile handles a failed wake: when an overlapping one of the
// same reply id (two jobs of one workflow run at its step) committed
// first, the primary key refused this one, and the answer is open. Any
// other failure stays the error.
func (s *Service) openedMeanwhile(ctx context.Context, r Request, failed error) error {
	if !errors.Is(failed, chat.ErrConflict) {
		return failed
	}
	m, err := s.store.MessageByID(ctx, r.ReplyID)
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return failed
	case err != nil:
		return err
	case m.AuthorID != r.AssistantID:
		return chat.ErrIDTaken
	}
	return nil
}

// check refuses a request whose asking does not fit its wake: a
// follow-up or a task as a mention or in a direct conversation, an event
// rule and a workflow as themselves; a workflow's for its owner.
func (r Request) check() error {
	if r.Wake.Kind == wakes.WakeWorkflow || r.Asked == chat.AskedByWorkflow {
		return r.checkWorkflow()
	}
	rule := r.Wake.Kind == wakes.WakeEventRule
	switch {
	case rule != (r.Asked == chat.AskedByEventRule):
		return fmt.Errorf("%w: an event rule's wake is asked as one, and only it", chat.ErrInvalidInput)
	case !rule && r.Asked != chat.AskedByMention && r.Asked != chat.AskedByDirect:
		return fmt.Errorf("%w: a wake is asked as a mention or in a direct conversation", chat.ErrInvalidInput)
	case !rule && r.MessageID != (uuid.UUID{}):
		return fmt.Errorf("%w: only an event rule's wake names a message", chat.ErrInvalidInput)
	}
	return nil
}

// checkWorkflow refuses a workflow's request that is not asked as one
// for its owner and billed to a channel or, a person's own, to their
// personal side, or names a message.
func (r Request) checkWorkflow() error {
	switch {
	case r.Wake.Kind != wakes.WakeWorkflow || r.Asked != chat.AskedByWorkflow:
		return fmt.Errorf("%w: a workflow's wake is asked as one, and only it", chat.ErrInvalidInput)
	case r.For == (uuid.UUID{}) || r.MessageID != (uuid.UUID{}) || (r.Wake.BilledChannelID == (uuid.UUID{})) != r.Wake.Personal:
		return fmt.Errorf("%w: a workflow's wake is for its owner, names the channel that pays (none for a person's own) and no message", chat.ErrInvalidInput)
	case r.Wake.Personal && r.Wake.Unowned:
		return fmt.Errorf("%w: a person's own workflow's wake is that person's", chat.ErrInvalidInput)
	}
	return nil
}

// checkUnowned refuses a wake no person asked (Wake.Unowned, which counts
// in no person's hour) unless it is for a workflow's own account: a
// service account, asking without a key. A person's or an assistant's
// wake cannot leave their hour so.
func (s *Service) checkUnowned(ctx context.Context, r Request) error {
	if !r.Wake.Unowned {
		return nil
	}
	if r.KeyID != (uuid.UUID{}) || r.Person.KeyID != (uuid.UUID{}) {
		return fmt.Errorf("%w: a wake no person asked has no key", chat.ErrInvalidInput)
	}
	kinds, err := s.k.Accounts().Kinds(ctx, []uuid.UUID{r.For})
	if err != nil {
		return fmt.Errorf("the kind of the wake's account: %w", err)
	}
	if kinds[r.For] != identity.KindService {
		return fmt.Errorf("%w: a wake no person asked is for a workflow's account", chat.ErrInvalidInput)
	}
	return nil
}

// Open inserts the queued reply of r in c and enqueues its job, once the
// invocations port admitted it (chat.Kernel.Invoke, ADR 0040), which logs
// it: a refused one closes the reply at once with the port's problem and
// enqueues nothing.
func Open(ctx context.Context, k chat.Kernel, tx chat.Store, events *chat.Events, c chat.Channel, r Request, at time.Time) error {
	requested, key, answer := r.For, r.KeyID, chat.Answer{State: chat.AnswerQueued, For: r.For}
	if r.Asked == chat.AskedByEventRule {
		requested, key, answer = r.AssistantID, uuid.UUID{}, chat.Answer{State: chat.AnswerQueued, To: r.MessageID, EventRule: r.Wake.ItemID}
	}
	if r.Asked == chat.AskedByWorkflow {
		// The owner's limits count it, with no key: a workflow acts without
		// the key that enabled it. Nobody waits on the answer to be told.
		key, answer = uuid.UUID{}, chat.Answer{State: chat.AnswerQueued, WorkflowRun: r.Wake.ItemID}
	}
	reply := chat.Message{
		ID: r.ReplyID, ChannelID: c.ID, AuthorID: r.AssistantID, CreatedAt: at,
		ThreadRootID: r.ThreadRootID, Answer: answer, Command: r.Command,
	}
	wake, by, err := causedBy(ctx, tx, r)
	if err != nil {
		return err
	}
	reply.Answer.WorkflowRun = cmp.Or(reply.Answer.WorkflowRun, by)
	// A wake that a message set off (an event rule) is one more hop than
	// that message; a follow-up, a task or a workflow goes on at its
	// run's own depth.
	depth := wake.AgentDepth
	if r.MessageID == (uuid.UUID{}) {
		depth = max(depth-1, 0)
	}
	in, err := invoke(ctx, k, tx, c, r, requested, depth)
	switch {
	case err != nil:
		return err
	case in.NotAsked:
		// As before invocations: the job runs, and its answer closes as
		// noAccess, since the assistant reads nothing there.
	case !in.Admitted():
		reply.Answer.State, reply.Answer.Problem, reply.Answer.ClosedAt = chat.AnswerFailed, in.Problem, at
	}
	// Without membership the reply shows what its call reads; a member's
	// has no grant.
	reply.ReadGrant = in.Invocation.Grant
	if err := tx.InsertMessage(ctx, reply); err != nil {
		return err
	}
	events.Add(chat.MessageEvent(chat.MessagePosted, reply))
	if in.Problem != "" {
		return nil
	}
	job := chat.AnswerJob{
		ReplyID: reply.ID, MessageID: r.MessageID, ChannelID: c.ID, ThreadRootID: r.ThreadRootID,
		AssistantID: r.AssistantID, RequestedBy: requested, KeyID: key, Asked: r.Asked, Wake: &wake, AgentDepth: wake.AgentDepth,
	}
	if err := tx.EnqueueAnswer(ctx, job); err != nil {
		return fmt.Errorf("enqueue answer: %w", err)
	}
	return nil
}

// invoke asks the invocations port about r's assistant in c, for the
// person who asked (requested), at the wake's depth.
func invoke(ctx context.Context, k chat.Kernel, tx chat.Store, c chat.Channel, r Request, requested uuid.UUID, depth int) (chat.Invoked, error) {
	member, err := memberOf(ctx, tx, c.ID, r.AssistantID)
	if err != nil {
		return chat.Invoked{}, err
	}
	// A wake no person is behind (an event rule's) is asked by no member:
	// only a member agent answers it. A person's reads what they read as
	// the caller its asker rebuilt (Request.Person: their key's scopes and
	// channel limit), as a message's author does (chat.AskerReadsOf).
	// A guest asks no agent that is no member (docs/explanation/guests.md), by a wake as by
	// a mention.
	askerMember, askerGuest := false, false
	if r.For != (uuid.UUID{}) && r.Asked != chat.AskedByEventRule {
		if askerMember, err = memberOf(ctx, tx, c.ID, r.For); err != nil {
			return chat.Invoked{}, err
		}
	}
	if askerMember {
		guests, err := k.Accounts().Guests(ctx, []uuid.UUID{r.For})
		if err != nil {
			return chat.Invoked{}, fmt.Errorf("check guests: %w", err)
		}
		askerGuest = len(guests) > 0
	}
	reads := chat.AskerReadsOf(r.asker(), askerMember, c.ID)
	members, err := chat.MembersFor(ctx, tx, c.ID, member)
	if err != nil {
		return chat.Invoked{}, err
	}
	return k.Invoke(ctx, chat.Invoke{
		AgentID: r.AssistantID, AgentKind: identity.KindAssistant, Member: member, Channel: c, ReplyID: r.ReplyID,
		Message: chat.Message{ID: r.MessageID, ChannelID: c.ID, ThreadRootID: r.ThreadRootID, AgentDepth: depth},
		AskerID: requested, AskerGuest: askerGuest, AskerMember: askerMember, AskerReads: reads, Asked: r.Asked, Members: members,
	})
}

// memberOf reports whether the account is a member of the channel.
func memberOf(ctx context.Context, tx chat.Store, channelID, userID uuid.UUID) (bool, error) {
	_, err := tx.Member(ctx, channelID, userID)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, chat.ErrNotFound):
		return false, nil
	default:
		return false, err
	}
}

// OpenTaskAnswer opens, as the calling assistant, an answer that shows a
// long job of a connector (an MCP task) in the thread of threadRootID,
// or in the conversation when it is zero: its progress is written into
// it and its result closes it. No job answers it; the assistant module
// follows the task. The assistant must be a member of a writable
// channel, as for any answer it writes, and runID its own open answer
// there, which started the job: an answer held for its person opens none
// (chat.ErrAnswerHeld), as everyone would read the job's result.
func (s *Service) OpenTaskAnswer(ctx context.Context, runID, channelID, threadRootID, forID uuid.UUID) (chat.MessageView, error) {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if !a.Joined() {
		return chat.MessageView{}, chat.ErrForbidden
	}
	if err := s.k.Postable(ctx, a, chat.ActPost); err != nil {
		return chat.MessageView{}, err
	}
	run, err := s.store.MessageByID(ctx, runID)
	if err != nil || run.ChannelID != channelID {
		return chat.MessageView{}, chat.ErrNotFound
	}
	if err := run.ShowsMore(a.Caller.UserID); err != nil {
		return chat.MessageView{}, err
	}
	if threadRootID != (uuid.UUID{}) {
		root, err := s.store.MessageByID(ctx, threadRootID)
		if err != nil || root.ChannelID != channelID || root.Deleted() {
			return chat.MessageView{}, chat.ErrNotFound
		}
	}
	reply := chat.Message{
		ID: uuid.NewV7(), ChannelID: channelID, AuthorID: a.Caller.UserID, CreatedAt: s.k.Now(),
		ThreadRootID: threadRootID, Answer: chat.Answer{State: chat.AnswerWriting, For: forID},
	}
	err = s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		if err := tx.InsertMessage(ctx, reply); err != nil {
			return err
		}
		events.Add(chat.MessageEvent(chat.MessagePosted, reply))
		return nil
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	return chat.MessageView{Message: reply, AuthorKind: identity.KindAssistant}, nil
}

// causedBy is r's wake at its place in a chain of agents: the depth of
// the run that set it, or of the message an event rule acted on, if that
// is deeper, so a rule that fires on an outside agent's message hands no
// more to other agents than the chain allows; and
// the workflow run that posted that message, zero for none.
func causedBy(ctx context.Context, tx chat.Store, r Request) (wakes.Wake, uuid.UUID, error) {
	wake := r.Wake
	if r.MessageID == (uuid.UUID{}) {
		return wake, uuid.UUID{}, nil
	}
	m, err := tx.MessageByID(ctx, r.MessageID)
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return wake, uuid.UUID{}, nil
	case err != nil:
		return wake, uuid.UUID{}, err
	}
	wake.AgentDepth = max(wake.AgentDepth, m.AgentDepth)
	return wake, m.Answer.WorkflowRun, nil
}

// asker is the person r is for as its caller rebuilt them (Person); one
// it did not rebuild is a browser session without a key, and with a key a
// caller with none of its scopes, which reads ids alone.
func (r Request) asker() identity.Principal {
	if r.Person.UserID == r.For && r.Person.KeyID == r.KeyID {
		return r.Person
	}
	return identity.Principal{UserID: r.For, KeyID: r.KeyID}
}
