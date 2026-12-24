// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// errNoCallers: a task reads a channel, and the reader cannot read as
// its owner.
var errNoCallers = errors.New("assistant: no callers to read a task's channel as its owner")

// maxChannelMessages is how many messages of a channel a run reads at
// most: it bounds the time where the messages cost next to nothing.
const maxChannelMessages = 2000

// readChannel puts the channel a task or a person's workflow step reads
// (Wake.ScopeID) into f, by its name: its newest messages with the replies
// in their threads as its owner may read them now, within limit tokens.
// Nothing when it reads no channel. An encrypted channel is never sent to
// a model (ADR 0006), and an owner who may no longer sign in or read it
// ends the run with noAccess.
func (rd *Reader) readChannel(ctx context.Context, j chat.AnswerJob, f *frame, limit int) error {
	if j.Wake.ScopeID == (uuid.UUID{}) {
		return nil
	}
	if rd.Callers == nil {
		return errNoCallers
	}
	owner, err := rd.Callers.PrincipalOf(ctx, j.RequestedBy, j.KeyID)
	if err == nil {
		owner, err = owner.Doing(identity.ScopeChatRead)
	}
	if err != nil {
		return chat.ErrForbidden
	}
	asOwner := identity.WithPrincipal(ctx, owner)
	c, err := rd.Chat.Channel(asOwner, j.Wake.ScopeID)
	if err != nil {
		return err
	}
	if c.Encrypted {
		return chat.ErrEncrypted
	}
	people, err := rd.Roster(ctx, j.ChannelID)
	if err != nil {
		return err
	}
	r := channelRead{chat: rd.Chat, people: people, limit: limit, taken: map[uuid.UUID]bool{}}
	if err := r.back(asOwner, c.ID); err != nil {
		return err
	}
	f.ChannelName = c.Name
	f.Channel, f.ChannelCut = r.newest()
	return nil
}

// channelRead reads a channel back from its newest message, each with the
// replies in its thread, until they cost limit tokens. A message and its
// replies are all newer than the message before it, so what it leaves out
// is older, but for new replies in a thread that began before.
type channelRead struct {
	chat   Conversations
	people runs.Roster
	limit  int
	lines  []runs.Line
	// taken are the messages read: a reply also sent to the channel is
	// listed there and in its thread.
	taken map[uuid.UUID]bool
	// used is what lines cost, read how many messages were listed, more
	// that some are left.
	used, read int
	more       bool
}

func (r *channelRead) back(ctx context.Context, channelID uuid.UUID) error {
	before := uuid.Max()
	for {
		page, err := r.chat.Messages(ctx, channelID, before, pageSize)
		if err != nil {
			return err
		}
		for _, m := range page.Items {
			if !r.take(m) {
				return nil
			}
			if m.Thread.Replies == 0 {
				continue
			}
			if err := r.replies(ctx, m.ID); err != nil {
				return err
			}
		}
		if before = page.Next; before == (uuid.UUID{}) {
			return nil
		}
	}
}

// replies reads a thread back; one deleted meanwhile has none.
func (r *channelRead) replies(ctx context.Context, rootID uuid.UUID) error {
	before := uuid.Max()
	for {
		page, err := r.chat.Replies(ctx, rootID, before, pageSize)
		if errors.Is(err, chat.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, m := range page.Items {
			if !r.take(m) {
				return nil
			}
		}
		if before = page.Next; before == (uuid.UUID{}) {
			return nil
		}
	}
}

// take adds m once, unless the budget is used up.
func (r *channelRead) take(m chat.MessageView) bool {
	if r.taken[m.ID] {
		return true
	}
	if r.used > r.limit || r.read >= maxChannelMessages {
		r.more = true
		return false
	}
	r.read++
	r.taken[m.ID] = true
	for _, l := range runs.Transcript(runs.WithoutAnswers([]chat.MessageView{m}), r.people, uuid.UUID{}) {
		if m.Reply() {
			l.Thread = m.ThreadRootID.String()
		}
		r.lines, r.used = append(r.lines, l), r.used+runs.Tokens(l)
	}
	return true
}

// newest are the newest lines within the budget, the oldest of them first,
// and whether older messages are left out.
func (r *channelRead) newest() (lines []runs.Line, cut bool) {
	// Ids are in the order of time.
	slices.SortFunc(r.lines, func(x, y runs.Line) int { return strings.Compare(x.ID, y.ID) })
	out := runs.Bounded(r.lines, r.limit)
	return out, r.more || len(out) < len(r.lines)
}
