// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Channels are chat's conversations as their callers read them: each
// with its members' roles. A caller who is no member reads a public
// channel without a role, and nothing else (chat.ErrNotFound).
type Channels struct {
	Of    map[uuid.UUID]chat.Channel
	Roles map[uuid.UUID]map[uuid.UUID]chat.Role
}

// NewChannels is no conversation.
func NewChannels() *Channels {
	return &Channels{Of: map[uuid.UUID]chat.Channel{}, Roles: map[uuid.UUID]map[uuid.UUID]chat.Role{}}
}

// Add adds c with the members of roles.
func (c *Channels) Add(ch chat.Channel, roles map[uuid.UUID]chat.Role) {
	c.Of[ch.ID], c.Roles[ch.ID] = ch, roles
}

// Channel implements invocations.Channels.
func (c *Channels) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.ChannelView{}, err
	}
	ch, ok := c.Of[id]
	role, member := c.Roles[id][p.UserID]
	if !ok || !member && ch.Kind != chat.KindPublic {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	return chat.ChannelView{Channel: ch, Role: role}, nil
}
