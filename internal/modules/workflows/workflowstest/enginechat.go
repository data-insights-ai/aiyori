// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

// Chat for the engine in memory (engine.go): what the definitions and the
// runs ask of chat, and the membership operations a template's part runs.

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Chat is chat in memory for the engine: channels by their members,
// messages, and the assistants' answers the steps open. It acts for the
// caller in the context, as chat does.
type Chat struct {
	mu      sync.Mutex
	now     func() time.Time
	members map[uuid.UUID]map[uuid.UUID]chat.Role
	// names are the channels' names (Name).
	names map[uuid.UUID]string
	// adds are the memberships AddNewMember created, for TakeBackAdd.
	adds     map[[2]uuid.UUID]chat.Member
	messages map[uuid.UUID]chat.MessageView
	order    []uuid.UUID
	wakes    []wake.Request
	// archived are the channels nobody posts in (Archive), answers who
	// pressed a message's buttons (Engine.Press).
	archived map[uuid.UUID]bool
	answers  map[uuid.UUID][]chat.InteractionAnswer
}

// Archive archives a channel.
func (c *Chat) Archive(channelID uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.archived[channelID] = true
}

// posts is why userID may not post in a channel, nil when they may.
func (c *Chat) posts(channelID, userID uuid.UUID) error {
	if _, member := c.member(channelID, userID); !member {
		return chat.ErrNotFound
	}
	if c.archived[channelID] {
		return chat.ErrArchived
	}
	return nil
}

// Join makes userID a member of channelID in role.
func (c *Chat) Join(channelID, userID uuid.UUID, role chat.Role) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.members[channelID] == nil {
		c.members[channelID] = map[uuid.UUID]chat.Role{}
	}
	c.members[channelID][userID] = role
}

// Name names a channel.
func (c *Chat) Name(channelID uuid.UUID, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.names[channelID] = name
}

// Posted is every message, in the order it was posted, with its text.
func (c *Chat) Posted() []chat.MessageView {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]chat.MessageView, len(c.order))
	for i, id := range c.order {
		out[i] = c.messages[id]
	}
	return out
}

// Wakes are the assistants' answers the steps asked for.
func (c *Chat) Wakes() []wake.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.wakes)
}

// CloseAnswer closes an assistant's answer with text, as the assistant
// module does when it answered.
func (c *Chat) CloseAnswer(id uuid.UUID, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.messages[id]
	m.Answer.State, m.Markdown = chat.AnswerDone, text
	c.messages[id] = m
}

func (c *Chat) caller(ctx context.Context) uuid.UUID {
	p, _ := identity.PrincipalFrom(ctx)
	return p.UserID
}

func (c *Chat) member(channelID, userID uuid.UUID) (chat.Role, bool) {
	role, ok := c.members[channelID][userID]
	return role, ok
}

// Autonomy lets automation act everywhere.
func (*Chat) Autonomy(context.Context, uuid.UUID) (identity.Autonomy, error) {
	return identity.AutonomyAct, nil
}

// Channel implements workflows.Chat: a private channel its members read.
func (c *Chat) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	role, ok := c.member(id, c.caller(ctx))
	if !ok {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	v := chat.ChannelView{Role: role}
	v.ID, v.Name, v.Kind = id, c.names[id], chat.KindPrivate
	if c.archived[id] {
		v.ArchivedAt = new(c.now())
	}
	return v, nil
}

// OwnerIDs implements workflows.Chat.
func (c *Chat) OwnerIDs(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return ownersOf(c.members[channelID]), nil
}

func ownersOf(members map[uuid.UUID]chat.Role) []uuid.UUID {
	var out []uuid.UUID
	for id, role := range members {
		if role == chat.RoleOwner {
			out = append(out, id)
		}
	}
	return out
}

// MayCreatePolls implements workflows.Chat.
func (c *Chat) MayCreatePolls(context.Context) error { return nil }

// Message implements runs.Chat.
func (c *Chat) Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.messages[id]
	if _, member := c.member(m.ChannelID, c.caller(ctx)); !ok || !member {
		return chat.MessageView{}, chat.ErrNotFound
	}
	return m, nil
}

// Bodies implements runs.Chat.
func (c *Chat) Bodies(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.member(channelID, c.caller(ctx)); !member {
		return nil, chat.ErrNotFound
	}
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		if m, ok := c.messages[id]; ok && m.ChannelID == channelID {
			out[id] = m.Markdown
		}
	}
	return out, nil
}

// Messages implements runs.Chat: a channel's messages outside threads.
func (c *Chat) Messages(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	return c.list(ctx, channelID, before, limit, func(m chat.MessageView) bool {
		return m.ChannelID == channelID && m.ThreadRootID == (uuid.UUID{})
	})
}

// Replies implements runs.Chat.
func (c *Chat) Replies(ctx context.Context, rootID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	c.mu.Lock()
	root, ok := c.messages[rootID]
	c.mu.Unlock()
	if !ok {
		return chat.Page[chat.MessageView]{}, chat.ErrNotFound
	}
	return c.list(ctx, root.ChannelID, before, limit, func(m chat.MessageView) bool { return m.ThreadRootID == rootID && m.ID != rootID })
}

func (c *Chat) list(ctx context.Context, channelID, before uuid.UUID, limit int, keep func(chat.MessageView) bool) (chat.Page[chat.MessageView], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.member(channelID, c.caller(ctx)); !member {
		return chat.Page[chat.MessageView]{}, chat.ErrNotFound
	}
	var out []chat.MessageView
	for _, m := range c.messages {
		if keep(m) && (before == (uuid.UUID{}) || m.ID.Compare(before) < 0) {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b chat.MessageView) int { return b.ID.Compare(a.ID) })
	return chat.Page[chat.MessageView]{Items: out[:min(limit, len(out))]}, nil
}

// CanPost implements runs.Chat: a member posts.
func (c *Chat) CanPost(ctx context.Context, channelID uuid.UUID, _ chat.NewMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.posts(channelID, c.caller(ctx))
}

// Readable implements runs.Chat.
func (c *Chat) Readable(_ context.Context, userID, channelID uuid.UUID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.member(channelID, userID); !member {
		return chat.ErrNotFound
	}
	return nil
}

// MemberIDs implements runs.Chat and datasets.Chat.
func (c *Chat) MemberIDs(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Collect(maps.Keys(c.members[channelID])), nil
}

// InteractionAnswers implements runs.Chat: for who posted the message.
func (c *Chat) InteractionAnswers(ctx context.Context, id, _ uuid.UUID, _ int) (chat.Page[chat.InteractionAnswer], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.messages[id].AuthorID != c.caller(ctx) {
		return chat.Page[chat.InteractionAnswer]{}, chat.ErrForbidden
	}
	return chat.Page[chat.InteractionAnswer]{Items: slices.Clone(c.answers[id])}, nil
}

// UpdateInteraction implements runs.Chat: who posted the message closes it.
func (c *Chat) UpdateInteraction(ctx context.Context, id uuid.UUID, change chat.InteractionChange) (chat.MessageView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.messages[id]; m.Interaction == nil || m.AuthorID != c.caller(ctx) || !change.Close {
		return chat.MessageView{}, chat.ErrForbidden
	}
	return c.closed(id), nil
}

// Post implements runs.Chat: once per id, by a member.
func (c *Chat) Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	author := c.caller(ctx)
	if err := c.posts(channelID, author); err != nil {
		return chat.MessageView{}, err
	}
	if m, ok := c.messages[in.ID]; ok {
		return m, nil
	}
	m := chat.MessageView{ID: in.ID, ChannelID: channelID, AuthorID: author, ThreadRootID: in.ThreadRootID, AuthorKind: identity.KindService}
	m.Markdown = in.Markdown
	if in.Interaction != nil {
		m.Interaction = &chat.InteractionView{MessageID: in.ID, UI: in.Interaction.UI}
	}
	c.messages[in.ID] = m
	c.order = append(c.order, in.ID)
	return m, nil
}

// MayAddMember answers as chat's: a member adds an account to the
// channel, and one in already is reported.
func (c *Chat) MayAddMember(ctx context.Context, channelID, userID, _ uuid.UUID) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.member(channelID, c.caller(ctx)); !member {
		return false, chat.ErrNotFound
	}
	_, already := c.member(channelID, userID)
	return already, nil
}

// AddMember implements runs.Chat: a member adds an account.
func (c *Chat) AddMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.member(channelID, c.caller(ctx)); !member {
		return chat.Member{}, chat.ErrForbidden
	}
	c.members[channelID][userID] = chat.RoleMember
	return chat.Member{ChannelID: channelID, UserID: userID, Role: chat.RoleMember}, nil
}

// AddNewMember answers as chat's: a member adds an account and learns
// whether this add created the membership.
func (c *Chat) AddNewMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	me := c.caller(ctx)
	if _, member := c.member(channelID, me); !member {
		return chat.Member{}, false, chat.ErrForbidden
	}
	if _, already := c.member(channelID, userID); already {
		return chat.Member{ChannelID: channelID, UserID: userID}, false, nil
	}
	c.members[channelID][userID] = chat.RoleMember
	m := chat.Member{ChannelID: channelID, UserID: userID, Role: chat.RoleMember, AddedBy: me, JoinedAt: c.now()}
	c.adds[[2]uuid.UUID{channelID, userID}] = m
	return m, true, nil
}

// TakeBackAdd answers as chat's: only the caller's own add of this very
// membership, in a channel the caller is still in.
func (c *Chat) TakeBackAdd(ctx context.Context, channelID, userID uuid.UUID, joinedAt time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.member(channelID, c.caller(ctx)); !member {
		return chat.ErrForbidden
	}
	if _, member := c.member(channelID, userID); !member {
		return chat.ErrNotFound
	}
	key := [2]uuid.UUID{channelID, userID}
	if m, ok := c.adds[key]; !ok || m.AddedBy != c.caller(ctx) || !m.JoinedAt.Equal(joinedAt) {
		return chat.ErrForbidden
	}
	delete(c.members[channelID], userID)
	delete(c.adds, key)
	return nil
}

// AdmitMember implements runs.Chat.
func (c *Chat) AdmitMember(_ context.Context, channelID, userID uuid.UUID) error {
	c.Join(channelID, userID, chat.RoleMember)
	return nil
}

// DropMember implements runs.Chat.
func (c *Chat) DropMember(_ context.Context, channelID, userID uuid.UUID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.members[channelID], userID)
	return nil
}

// WakeAssistant implements runs.Chat: the assistant's answer opens, once
// per reply id, where the step asked.
func (c *Chat) WakeAssistant(_ context.Context, r wake.Request) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.messages[r.ReplyID]; ok {
		return nil
	}
	c.wakes = append(c.wakes, r)
	c.messages[r.ReplyID] = chat.MessageView{
		ID: r.ReplyID, ChannelID: r.ChannelID, AuthorID: r.AssistantID, ThreadRootID: r.ThreadRootID,
		Answer:     chat.Answer{State: chat.AnswerQueued, WorkflowRun: r.Wake.ItemID},
		AuthorKind: identity.KindAssistant,
	}
	c.order = append(c.order, r.ReplyID)
	return nil
}

// CancelAnswer implements runs.Chat.
func (c *Chat) CancelAnswer(_ context.Context, replyID, _, _ uuid.UUID) (chat.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.messages[replyID]
	if !ok {
		return chat.Message{}, chat.ErrNotFound
	}
	m.Answer.State, m.Answer.Problem = chat.AnswerFailed, chat.ProblemCanceled
	c.messages[replyID] = m
	return m.Message, nil
}

// DocumentsChannel implements datasets.Chat.
func (c *Chat) DocumentsChannel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	return c.Channel(ctx, id)
}

// InGroups implements datasets.Chat; there are no groups.
func (*Chat) InGroups(context.Context, uuid.UUID, []uuid.UUID) (bool, error) { return false, nil }
