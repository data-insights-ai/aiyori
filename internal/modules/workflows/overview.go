// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"encoding/base64"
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
func (s *Service) ListAll(ctx context.Context, cursor string, limit int) ([]Workflow, string, error) {
	return s.listAll(ctx, cursor, limit, func(Workflow) bool { return true })
}

// listAll is ListAll of the workflows keep keeps.
func (s *Service) listAll(ctx context.Context, cursor string, limit int, keep func(Workflow) bool) (out []Workflow, next string, err error) {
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
			w, shown, err := s.overviewed(ctx, p, channels, w, keep)
			if err != nil {
				return nil, "", err
			}
			if !shown {
				continue
			}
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

// ListWorkspace returns every workspace workflow, oldest first, for an
// admin, each with the channels it paused in: the admins' overview shows
// them apart from the channels' workflows. They are one page, as the
// workspace holds at most the policy's workflows per channel of them.
func (s *Service) ListWorkspace(ctx context.Context) ([]Workflow, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	out, err := s.p.Store.Workflows(ctx, uuid.UUID{})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	paused, err := s.p.Store.PausedChannels(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Manageable, out[i].PausedChannels = true, paused[out[i].ID]
	}
	return out, nil
}

// ListChannels is ListAll of the channels' workflows alone.
func (s *Service) ListChannels(ctx context.Context, cursor string, limit int) ([]Workflow, string, error) {
	return s.listAll(ctx, cursor, limit, func(w Workflow) bool { return !w.Workspace() })
}

// overviewed is w as the admin p sees it in the overview, and whether
// they see it: none that keep leaves out; a workspace workflow is the
// admins' own, of no channel (its label says where); a channel's only
// where p reads the channel and it is not end-to-end encrypted.
func (s *Service) overviewed(
	ctx context.Context, p identity.Principal, channels map[uuid.UUID]*chat.ChannelView, w Workflow, keep func(Workflow) bool,
) (Workflow, bool, error) {
	if !keep(w) {
		return w, false, nil
	}
	if w.Workspace() {
		w.Manageable = true
		return w, true, nil
	}
	c, err := s.readable(ctx, channels, w.ChannelID)
	if err != nil || c == nil || c.Encrypted {
		return w, false, err
	}
	w.Manageable = manager(p, *c) == nil
	return w, true, nil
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
	case chat.Unreadable(err):
		seen[id] = nil
		return nil, nil
	case err != nil:
		return nil, err
	}
	seen[id] = &c
	return &c, nil
}
