// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// The fakes of a channel part's operations, beside the memberships in
// fakes_test.go.

func (c *chats) CheckNewChannel(_ context.Context, req channels.NewChannel) (chat.Channel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	name, err := chat.NormalizeChannelName(req.Name)
	if err != nil {
		return chat.Channel{}, err
	}
	if c.names[name] {
		return chat.Channel{}, chat.ErrConflict
	}
	return chat.Channel{ID: uuid.NewV7(), Name: name, Kind: req.Kind, Topic: req.Topic}, nil
}

func (c *chats) CheckNewMembers(_ context.Context, userIDs, _ []uuid.UUID) error {
	for _, id := range userIDs {
		if !slices.Contains(c.people, id) {
			return chat.ErrNotFound
		}
	}
	return nil
}

func (c *chats) CreateChannel(ctx context.Context, req channels.NewChannel) (chat.ChannelView, error) {
	made, err := c.CheckNewChannel(ctx, req)
	if err != nil {
		return chat.ChannelView{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.names == nil {
		c.names = map[string]bool{}
	}
	c.names[made.Name] = true
	c.say(made.ID, made.Name, made.Topic)
	c.made = append(c.made, made.ID)
	c.members[made.ID] = map[uuid.UUID]chat.Role{caller(ctx).UserID: chat.RoleOwner}
	return chat.ChannelView{Channel: made}, nil
}

func (c *chats) AddMember(ctx context.Context, channel, user uuid.UUID) (chat.Member, error) {
	m, _, err := c.AddNewMember(ctx, channel, user)
	return m, err
}

func (c *chats) DiscardChannel(ctx context.Context, channel uuid.UUID) error {
	if err := c.owns(ctx, channel); err != nil {
		return err
	}
	c.discarded = append(c.discarded, channel)
	return nil
}

func (c *chats) UpdateChannel(ctx context.Context, channel uuid.UUID, change channels.ChannelChange) (chat.ChannelView, error) {
	if err := c.owns(ctx, channel); err != nil {
		return chat.ChannelView{}, err
	}
	if change.Archived != nil && *change.Archived {
		c.archived = append(c.archived, channel)
	}
	now, err := c.Channel(ctx, channel)
	if err != nil {
		return now, err
	}
	if was := change.Was; was != nil && (was.Name != now.Name || was.Topic != now.Topic) {
		return chat.ChannelView{}, chat.ErrConflict
	}
	if change.Name != nil && change.Topic != nil {
		c.say(channel, *change.Name, *change.Topic)
	}
	return c.Channel(ctx, channel)
}

// say sets a channel's name and topic.
func (c *chats) say(channel uuid.UUID, name, topic string) {
	if c.called == nil {
		c.called = map[uuid.UUID]string{}
	}
	if c.topics == nil {
		c.topics = map[uuid.UUID]string{}
	}
	c.called[channel], c.topics[channel] = name, topic
}

func (c *chats) owns(ctx context.Context, channel uuid.UUID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if role, _ := c.role(channel, caller(ctx).UserID); role != chat.RoleOwner {
		return chat.ErrForbidden
	}
	return nil
}

// labelSet is a workspace with the label customer.
type labelSet struct {
	customer uuid.UUID
	put      map[uuid.UUID][]uuid.UUID
	fails    error
}

func (l *labelSet) Labels(context.Context) ([]labels.Label, error) {
	return []labels.Label{{ID: l.customer, Name: "customer"}}, nil
}

func (l *labelSet) Add(_ context.Context, channel, label uuid.UUID) error {
	if l.fails != nil {
		return l.fails
	}
	l.put[channel] = append(l.put[channel], label)
	return nil
}

// guestList answers as invitations: a session's caller, each row its own
// outcome.
type guestList struct {
	rows   []invitations.InviteRequest
	issued []uuid.UUID
	// refuses is each row's refusal.
	refuses error
	// most is how many rows go through before the calls fail; 0 for all.
	most int
}

var errInvites = errors.New("the database is gone")

func (g *guestList) Invites(ctx context.Context, rows []invitations.InviteRequest) ([]invitations.InviteResult, error) {
	if caller(ctx).ViaKey() || !caller(ctx).ActsAsAdmin() {
		return nil, identity.ErrForbidden
	}
	if g.most > 0 && len(g.rows)+len(rows) > g.most {
		return nil, errInvites
	}
	g.rows = append(g.rows, rows...)
	out := make([]invitations.InviteResult, len(rows))
	for i, r := range rows {
		out[i] = invitations.InviteResult{Email: r.Email, Err: g.refuses}
		if g.refuses != nil {
			continue
		}
		id := uuid.NewV7()
		g.issued = append(g.issued, id)
		out[i].Issued = invitations.IssuedInvite{Invite: identity.Invite{ID: id, Email: r.Email}, Link: "https://aiyori.example/invite#link"}
	}
	return out, nil
}
