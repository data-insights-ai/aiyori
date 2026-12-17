// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// overviewReads bounds how many store pages one overview page reads while
// it leaves out workflows the admin may not see; past it the page ends
// short with a cursor, so a workspace of private channels costs no more.
const overviewReads = 10

// ListAll returns up to limit of the workspace's workflows after a
// cursor, by id, for an admin: the admins' overview. It keeps chat's
// privacy, as the channel's own list does: a workflow of a channel the
// admin cannot read (a private one they are not in) or that is end-to-end
// encrypted is left out, and Manageable says what they may change there.
// A key limited to channels sees only those whose every place is one of
// them. What it leaves out is read past, so the page fills up and says
// nothing of how many were left out. next is the cursor of the page
// after; zero when the store has none.
func (s *Service) ListAll(ctx context.Context, after uuid.UUID, limit int) (out []Workflow, next uuid.UUID, err error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	if !p.ActsAsAdmin() {
		return nil, uuid.UUID{}, ErrForbidden
	}
	channels := map[uuid.UUID]*chat.ChannelView{}
	for range overviewReads {
		page, err := s.p.Store.All(ctx, after, limit)
		if err != nil {
			return nil, uuid.UUID{}, err
		}
		for _, w := range page {
			after = w.ID
			c, err := s.readable(ctx, channels, w.ChannelID)
			if err != nil {
				return nil, uuid.UUID{}, err
			}
			if c == nil || c.Encrypted || !reaches(p, w) {
				continue
			}
			w.Manageable = manager(p, *c) == nil
			if out = append(out, w); len(out) == limit {
				return out, w.ID, nil
			}
		}
		if len(page) < limit {
			return out, uuid.UUID{}, nil
		}
	}
	return out, after, nil
}

// readable is the channel as the caller reads it, nil when they may not,
// each channel asked once.
func (s *Service) readable(ctx context.Context, seen map[uuid.UUID]*chat.ChannelView, id uuid.UUID) (*chat.ChannelView, error) {
	if c, ok := seen[id]; ok {
		return c, nil
	}
	c, err := s.p.Chat.Channel(ctx, id)
	switch {
	case errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden):
		seen[id] = nil
		return nil, nil
	case err != nil:
		return nil, err
	}
	seen[id] = &c
	return &c, nil
}
