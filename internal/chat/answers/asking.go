// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Asker is which assistants a message asks and opening their answers:
// the steps of a post (ToAnswer, Open, Observe) and asking again (Ask,
// ObserveAnswer). Posting (internal/chat/messages) builds its own.
type Asker struct {
	k     chat.Kernel
	store chat.Store
}

// NewAsker builds the asking on chat's core and store.
func NewAsker(core *chat.Service, store chat.Store) Asker {
	return Asker{k: core.Kernel(), store: store}
}

// Asked is which assistants a message asks, and those it names but does
// not, and how it asks them: by a mention, by being written in a direct
// conversation of one person with an assistant (directAssistant), or in
// a channel its observer reads (ObserveAnswer).
type Asked struct {
	Ask      []uuid.UUID
	NotAsked []chat.NotAsked
	By       chat.Asking
	// Visiting are those of Ask that are no members of the conversation:
	// only the invocations port admits them (Open, ADR 0040). One it does
	// not is told to the author as its notice, where there is one (nil
	// for an assistant the author may not see), as today's notMember.
	Visiting map[uuid.UUID]*chat.NotAsked
	// External are the enabled service accounts it names that are no
	// members: the port decides whether they are invoked as external
	// agents; they never get an answer chat opens for them.
	External []uuid.UUID
	// Run is the workflow run that posted the message (chat.AnswerJob.Run).
	Run chat.WorkflowRun
	// Step is the agent that runs outside which a workflow's step asks.
	Step *chat.AgentAsk
}

// ToAnswer is which assistants a new message asks: of those its text
// names (mentions.Set.Named, never a broadcast's), the enabled assistants
// that are members of the channel, at most MaxAssistantMentions. In a
// public channel a mention reaches every enabled account, someone else's
// assistant too; only membership, which its owner or an admin grants
// (Addable), lets an assistant answer, so a message never starts one that
// was not let in. A message an assistant wrote asks none and reports
// none, so assistants never set each other off.
//
// The others it names are notAsked, but only those the author may see
// and bring in, so a mention reveals no account: an enabled assistant the
// author may add (Addable: the organization's, their own, any for an
// admin) as notMember or limit, and a disabled one only when the author
// manages it (Manages: their own, any for an admin). Someone else's
// personal assistant and every other disabled one are dropped without a
// word, like an unknown id.
//
// In a direct conversation of one person with an assistant, every message
// of the person asks it, named or not (docs/explanation/assistants.md#who-pays).
// In a channel whose assistant mode is off it asks none, and tells the
// author of each it would have asked (NotAskedOff).
func (s Asker) ToAnswer(ctx context.Context, a chat.Access, author identity.Kind, ids []uuid.UUID) (Asked, error) {
	if author == identity.KindAssistant {
		return Asked{}, nil
	}
	ids, direct, err := s.withDirect(ctx, a, author, ids)
	if err != nil {
		return Asked{}, err
	}
	if len(ids) == 0 {
		return Asked{}, nil
	}
	kinds, err := s.k.Accounts().Kinds(ctx, ids)
	if err != nil {
		return Asked{}, fmt.Errorf("look up mentioned accounts: %w", err)
	}
	agents := slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool {
		return kinds[id] != identity.KindAssistant && kinds[id] != identity.KindService
	})
	if len(agents) == 0 {
		return Asked{}, nil
	}
	enabled, err := s.k.Accounts().ActiveOf(ctx, agents)
	if err != nil {
		return Asked{}, fmt.Errorf("check assistants: %w", err)
	}
	out := Asked{By: chat.AskedByMention}
	if direct != (uuid.UUID{}) {
		out.By = chat.AskedByDirect
	}
	for _, id := range agents {
		if kinds[id] == identity.KindService {
			if err := s.external(ctx, a, id, slices.Contains(enabled, id), &out); err != nil {
				return Asked{}, err
			}
			continue
		}
		if err := s.sort(ctx, a, id, slices.Contains(enabled, id), &out); err != nil {
			return Asked{}, err
		}
	}
	return out.switchedOff(a.Channel), nil
}

// disabledNotice reports the disabled assistant id when the caller
// manages it.
func (s Asker) disabledNotice(ctx context.Context, id uuid.UUID, out *Asked) error {
	managed, err := s.k.Accounts().Manages(ctx, []uuid.UUID{id})
	if err != nil {
		return fmt.Errorf("check assistants: %w", err)
	}
	if len(managed) > 0 {
		out.NotAsked = append(out.NotAsked, chat.NotAsked{AssistantID: id, Reason: chat.NotAskedDisabled})
	}
	return nil
}

// enabledNotice reports the enabled assistant id that was not asked, a
// member over the limit or not a member, when the caller may add it.
func (s Asker) enabledNotice(ctx context.Context, a chat.Access, id uuid.UUID, member bool, out *Asked) error {
	visible, err := s.addable(ctx, id)
	if err != nil || !visible {
		return err
	}
	if member {
		out.NotAsked = append(out.NotAsked, chat.NotAsked{AssistantID: id, Reason: chat.NotAskedLimit})
		return nil
	}
	out.NotAsked = append(out.NotAsked, notMember(a, id))
	return nil
}

// notMember is the notice that the assistant id is no member of a's
// channel, and whether the author may add it there.
func notMember(a chat.Access, id uuid.UUID) chat.NotAsked {
	// AddMember allows no direct conversation or archived channel.
	here := a.Channel.Kind != chat.KindDirect && !a.Channel.Archived() && (a.Joined() || a.Admin())
	return chat.NotAsked{AssistantID: id, Reason: chat.NotAskedNotMember, Addable: here}
}

// addable is whether the caller may bring the account into a
// conversation (Accounts.Addable).
func (s Asker) addable(ctx context.Context, id uuid.UUID) (bool, error) {
	err := s.k.Accounts().Addable(ctx, []uuid.UUID{id})
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, identity.ErrNotFound), errors.Is(err, chat.ErrNotFound):
		return false, nil
	default:
		return false, fmt.Errorf("check accounts: %w", err)
	}
}

func (s Asker) isMember(ctx context.Context, channelID, userID uuid.UUID) (bool, error) {
	_, err := s.store.Member(ctx, channelID, userID)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, chat.ErrNotFound):
		return false, nil
	default:
		return false, err
	}
}

// Ask has an assistant answer a message that named it but did not ask it,
// typically after its author added it to the conversation. Only the
// message's author asks, while they may post there, and only an assistant
// the message's current text names that is now an enabled member
// (ErrConflict otherwise, with the reason); one the caller may not see
// answers as one the message does not name (errNotNamed). A message asks
// each assistant once: one that has an answer to it, open or closed, from
// the post or an earlier ask, is ErrAnsweredOnce, which the store's
// unique key on the answer and its message decides inside the
// transaction, so a retry or a double click starts no second run. It
// opens the answer as the mention would have, in the message's thread;
// the assistant reads the conversation up to the message, bounded like a
// mention by the runs per person and hour.
func (s Asker) Ask(ctx context.Context, messageID, assistantID uuid.UUID) (chat.MessageView, error) {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if err := s.askable(ctx, m, a); err != nil {
		return chat.MessageView{}, err
	}
	kind, err := s.k.AuthorKind(ctx, m.AuthorID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if direct, err := s.directAssistant(ctx, a, kind); err != nil {
		return chat.MessageView{}, err
	} else if direct != assistantID {
		if err := s.names(ctx, m, assistantID); err != nil {
			return chat.MessageView{}, err
		}
	}
	asked, err := s.ToAnswer(ctx, a, kind, []uuid.UUID{assistantID})
	if err != nil {
		return chat.MessageView{}, err
	}
	asked = asked.only(assistantID)
	// Only a person's own workflow posts as someone who can ask again.
	if by := m.Automation; by != nil {
		asked.Run = chat.WorkflowRun{WorkflowID: by.WorkflowID, ID: m.Answer.WorkflowRun, Depth: by.RunDepth}
	}
	if len(asked.NotAsked) > 0 {
		return chat.MessageView{}, fmt.Errorf("%w: agentId: %s", chat.ErrConflict, asked.NotAsked[0].Reason)
	}
	if len(asked.Ask) == 0 {
		return chat.MessageView{}, errNotNamed
	}
	var replies []chat.Message
	var notAsked []chat.NotAsked
	err = s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		// A removal may commit after the checks before the transaction.
		if err := chat.StillMember(ctx, tx, a); err != nil {
			return err
		}
		replies, notAsked, err = Open(ctx, s.k, tx, events, a, m, asked, s.k.Now())
		return err
	})
	switch {
	case err != nil:
		return chat.MessageView{}, err
	case len(notAsked) > 0:
		return chat.MessageView{}, fmt.Errorf("%w: agentId: %s", chat.ErrConflict, notAsked[0].Reason)
	case len(replies) == 0:
		return chat.MessageView{}, errNotNamed
	}
	return chat.MessageView{Message: replies[0], AuthorKind: identity.KindAssistant}, nil
}

// errNotNamed answers Ask for an assistant the message does not name and
// for one the caller may not see alike, so Asked reveals no account.
var errNotNamed = fmt.Errorf("%w: agentId: the message names no assistant the caller may ask", chat.ErrInvalidInput)

// names checks that the current text of m names the account id.
func (s Asker) names(ctx context.Context, m chat.Message, id uuid.UUID) error {
	versions, err := s.store.LatestVersions(ctx, m.ChannelID, []uuid.UUID{m.ID})
	if err != nil {
		return err
	}
	if !slices.Contains(mentions.Parse(versions[m.ID].Markdown).People, id) {
		return errNotNamed
	}
	return nil
}

// directAssistant is the assistant of a direct conversation of exactly
// one person, the author, and one assistant; zero for any other
// conversation or author. Every message of the person there asks it.
func (s Asker) directAssistant(ctx context.Context, a chat.Access, author identity.Kind) (uuid.UUID, error) {
	members := a.Channel.DirectMembers()
	if a.Channel.Kind != chat.KindDirect || author != identity.KindPerson || len(members) != 2 {
		return uuid.UUID{}, nil
	}
	other := members[0]
	if other == a.Caller.UserID {
		other = members[1]
	}
	kinds, err := s.k.Accounts().Kinds(ctx, []uuid.UUID{other})
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("look up the conversation's members: %w", err)
	}
	if kinds[other] != identity.KindAssistant {
		return uuid.UUID{}, nil
	}
	return other, nil
}

// only keeps of asked what concerns the assistant id.
func (asked Asked) only(id uuid.UUID) Asked {
	asked.Ask = slices.DeleteFunc(asked.Ask, func(x uuid.UUID) bool { return x != id })
	asked.NotAsked = slices.DeleteFunc(asked.NotAsked, func(n chat.NotAsked) bool { return n.AssistantID != id })
	asked.External = nil
	return asked
}

// withDirect puts the assistant of a direct conversation with it
// (directAssistant) first among ids, named or not, and returns it too.
func (s Asker) withDirect(ctx context.Context, a chat.Access, author identity.Kind, ids []uuid.UUID) ([]uuid.UUID, uuid.UUID, error) {
	direct, err := s.directAssistant(ctx, a, author)
	if err != nil || direct == (uuid.UUID{}) || slices.Contains(ids, direct) {
		return ids, direct, err
	}
	return append([]uuid.UUID{direct}, ids...), direct, nil
}

// askerKey is the API key the caller asks with when they wrote the
// message that asks (chat.AnswerJob.KeyID); zero for a browser session.
func askerKey(ctx context.Context, author uuid.UUID) uuid.UUID {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || p.UserID != author {
		return uuid.UUID{}
	}
	return p.KeyID
}

// Observe enqueues, in the transaction of the new message m, the job of
// the channel's observer to read it: only in observe mode and not while
// it is paused (PauseObserving), for a message of a person with text that
// does not ask the observer already (its mention answers then). An
// assistant's message is never observed, so assistants do not set each
// other off, nor a service account's.
func Observe(ctx context.Context, tx chat.Store, c chat.Channel, m chat.Message, author identity.Kind, text string, asked Asked) error {
	if c.AssistantMode != chat.AssistantObserve || c.Encrypted || author != identity.KindPerson || text == "" ||
		slices.Contains(asked.Ask, c.ObserverID) || c.ObservePause.Until.After(m.CreatedAt) {
		return nil
	}
	return tx.EnqueueObserve(ctx, chat.ObserveJob{
		DecisionID: uuid.NewV7(), MessageID: m.ID, ChannelID: c.ID, ThreadRootID: m.ThreadRootID,
		AssistantID: c.ObserverID, AuthorID: m.AuthorID,
	})
}

// askable refuses an ask on a message that is not the caller's own, open
// one, on a system line, and in a conversation that takes no message, a
// direct one with a deactivated person included.
func (s Asker) askable(ctx context.Context, m chat.Message, a chat.Access) error {
	if !a.Joined() || m.AuthorID != a.Caller.UserID || m.Deleted() || m.Answer.State != "" {
		return chat.ErrForbidden
	}
	if m.System != nil {
		return chat.ErrSystemMessage
	}
	return s.k.Postable(ctx, a, chat.ActOf(m.ThreadRootID, m.AlsoInChannel))
}

// ObserveAnswer opens the observer's answer to a message of its channel
// and enqueues its job (AskedByObserver), as a mention would, in the
// message's thread. Only the channel's observer calls it, as itself,
// while the channel is in observe mode and it is a member of a writable
// channel, for a message of someone else that is no answer. A message
// asks each assistant once, so a job of the observer that runs again
// gets ErrAnsweredOnce.
func (s Asker) ObserveAnswer(ctx context.Context, messageID uuid.UUID) (chat.MessageView, error) {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	c := a.Channel
	if c.AssistantMode != chat.AssistantObserve || c.ObserverID != a.Caller.UserID || !a.Joined() ||
		m.Deleted() || m.Answer.State != "" || m.AuthorID == a.Caller.UserID {
		return chat.MessageView{}, chat.ErrForbidden
	}
	if m.System != nil {
		return chat.MessageView{}, chat.ErrSystemMessage
	}
	if err := s.k.Postable(ctx, a, chat.ActPost); err != nil {
		return chat.MessageView{}, err
	}
	asked := Asked{Ask: []uuid.UUID{a.Caller.UserID}, By: chat.AskedByObserver}
	var replies []chat.Message
	err = s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		replies, _, err = Open(ctx, s.k, tx, events, a, m, asked, s.k.Now())
		return err
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	if len(replies) == 0 {
		return chat.MessageView{}, chat.ErrForbidden
	}
	return chat.MessageView{Message: replies[0], AuthorKind: identity.KindAssistant}, nil
}
