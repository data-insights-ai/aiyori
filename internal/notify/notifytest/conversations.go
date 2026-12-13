// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notifytest

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Conversations is a notify.Conversations of fixed answers: members and
// texts per conversation, the caller's unread ones, disabled accounts.
type Conversations struct {
	MembersOf map[uuid.UUID][]uuid.UUID
	Texts     map[uuid.UUID]string
	Pending   []notify.Conversation
	// Threads are the caller's followed threads with unread replies.
	Threads  []notify.Thread
	Disabled map[uuid.UUID]bool
	// Public are the channels everyone may read, members or not.
	Public map[uuid.UUID]bool
	// ReadTo are how far people read, by conversation or thread root.
	ReadTo map[uuid.UUID]map[uuid.UUID]uuid.UUID
	// AfterReadStates, when set, runs after each ReadStates has answered:
	// a test moves a read position there, as another relay may meanwhile.
	AfterReadStates func()
	// Listed counts the calls of Members, a conversation's whole member list.
	Listed int
}

// NewConversations returns empty answers.
func NewConversations() *Conversations {
	return &Conversations{MembersOf: map[uuid.UUID][]uuid.UUID{}, Texts: map[uuid.UUID]string{}, Disabled: map[uuid.UUID]bool{}, Public: map[uuid.UUID]bool{},
		ReadTo: map[uuid.UUID]map[uuid.UUID]uuid.UUID{}}
}

// Members implements notify.Conversations.
func (c *Conversations) Members(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	c.Listed++
	members, ok := c.MembersOf[channelID]
	if !ok {
		return nil, notify.ErrNotFound
	}
	return members, nil
}

// MemberCount implements notify.Conversations.
func (c *Conversations) MemberCount(_ context.Context, channelID uuid.UUID, most int) (int, error) {
	return min(len(c.MembersOf[channelID]), most), nil
}

// Text implements notify.Conversations.
func (c *Conversations) Text(_ context.Context, _, messageID uuid.UUID) (string, bool, error) {
	text, ok := c.Texts[messageID]
	return text, ok, nil
}

// Unread implements notify.Conversations.
func (c *Conversations) Unread(context.Context) ([]notify.Conversation, error) {
	return append([]notify.Conversation(nil), c.Pending...), nil
}

// UnreadThreads implements notify.Conversations.
func (c *Conversations) UnreadThreads(_ context.Context, max int) ([]notify.Thread, error) {
	return append([]notify.Thread(nil), c.Threads[:min(max, len(c.Threads))]...), nil
}

// Readable implements notify.Conversations: members read, and everyone a
// public channel.
func (c *Conversations) Readable(_ context.Context, userID, channelID uuid.UUID) error {
	if c.Public[channelID] || slices.Contains(c.MembersOf[channelID], userID) {
		return nil
	}
	return notify.ErrNotFound
}

// ReadStates implements notify.Conversations from ReadTo: read up to the
// message or past it.
func (c *Conversations) ReadStates(_ context.Context, channelID, threadRootID, messageID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	place := channelID
	if threadRootID != (uuid.UUID{}) {
		place = threadRootID
	}
	out := map[uuid.UUID]bool{}
	for _, id := range ids {
		if at, ok := c.ReadTo[place][id]; ok {
			out[id] = at.Compare(messageID) >= 0
		}
	}
	if c.AfterReadStates != nil {
		c.AfterReadStates()
	}
	return out, nil
}

// Reachable implements notify.Conversations: members of the conversation
// (anyone for a zero id) whose account is not in Disabled.
func (c *Conversations) Reachable(_ context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		member := channelID == (uuid.UUID{}) || slices.Contains(c.MembersOf[channelID], id)
		if member && !c.Disabled[id] {
			out = append(out, id)
		}
	}
	return out, nil
}
