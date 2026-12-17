// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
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
// A key limited to channels is no admin here (ActsAsAdmin). What it
// leaves out is read past, so the page fills up. next is the cursor of
// the page after, empty when the store has none: the place the reading
// stopped, which may be a workflow left out, sealed to the admin so it
// names nothing they cannot see.
func (s *Service) ListAll(ctx context.Context, cursor string, limit int) (out []Workflow, next string, err error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, "", err
	}
	if !p.ActsAsAdmin() {
		return nil, "", ErrForbidden
	}
	after, err := s.openCursor(ctx, p, cursor)
	if err != nil {
		return nil, "", err
	}
	channels := map[uuid.UUID]*chat.ChannelView{}
	for range overviewReads {
		page, err := s.p.Store.All(ctx, after, limit)
		if err != nil {
			return nil, "", err
		}
		for _, w := range page {
			after = w.ID
			c, err := s.readable(ctx, channels, w.ChannelID)
			if err != nil {
				return nil, "", err
			}
			if c == nil || c.Encrypted {
				continue
			}
			w.Manageable = manager(p, *c) == nil
			if out = append(out, w); len(out) == limit {
				next, err := s.sealCursor(ctx, p, w.ID)
				return out, next, err
			}
		}
		if len(page) < limit {
			return out, "", nil
		}
	}
	next, err = s.sealCursor(ctx, p, after)
	return out, next, err
}

// The binding of an overview cursor: its use and its admin, so a cursor
// opens for none else.
func cursorBinding(p identity.Principal) []string {
	return []string{"workflows.overview", p.UserID.String()}
}

func (s *Service) sealCursor(ctx context.Context, p identity.Principal, after uuid.UUID) (string, error) {
	sealed, err := s.p.Cursors.Seal(ctx, after[:], cursorBinding(p)...)
	if err != nil {
		return "", fmt.Errorf("seal the overview's cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// openCursor is the id a cursor sealed; none for no cursor. One this API
// did not give this admin is invalid input.
func (s *Service) openCursor(ctx context.Context, p identity.Principal, cursor string) (uuid.UUID, error) {
	if cursor == "" {
		return uuid.UUID{}, nil
	}
	sealed, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return uuid.UUID{}, paging.InvalidCursor(ErrInvalidInput)
	}
	plain, err := s.p.Cursors.Open(ctx, sealed, cursorBinding(p)...)
	if err != nil || len(plain) != len(uuid.UUID{}) {
		return uuid.UUID{}, paging.InvalidCursor(ErrInvalidInput)
	}
	return uuid.UUID(plain), nil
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
