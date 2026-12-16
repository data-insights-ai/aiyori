// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// LogPage is one page of the log, newest first; Next is the cursor of
// the next, the nil id after the last.
type LogPage struct {
	Items []Invocation
	Next  uuid.UUID
}

// AdminLog is every invocation, by ids, for an admin (ADR 0040, "Who sees
// it"), narrowed to one agent or one conversation when they are set.
func (s *Service) AdminLog(ctx context.Context, agent, channel, after uuid.UUID, limit int) (LogPage, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return LogPage{}, err
	}
	if !p.ActsAsAdmin() {
		return LogPage{}, ErrForbidden
	}
	f := LogFilter{Channel: channel}
	if agent != (uuid.UUID{}) {
		f.Agents = []uuid.UUID{agent}
	}
	return s.page(ctx, f, after, limit)
}

// OwnerLog is the invocations of an agent the caller owns, as its owner
// may see them: who else asked is someone else's data, and where the
// owner is no member the conversation, the message and the reply stay
// unnamed (ADR 0040, "Who sees it"). ErrNotFound for an agent the caller
// does not own.
func (s *Service) OwnerLog(ctx context.Context, agent, after uuid.UUID, limit int) (LogPage, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return LogPage{}, err
	}
	owned, err := s.owned(ctx, p.UserID)
	if err != nil {
		return LogPage{}, err
	}
	if !slices.Contains(owned, agent) {
		return LogPage{}, ErrNotFound
	}
	page, err := s.page(ctx, LogFilter{Agents: []uuid.UUID{agent}}, after, limit)
	if err != nil {
		return LogPage{}, err
	}
	page.Items, err = s.asOwnerSees(ctx, p.UserID, page.Items)
	return page, err
}

// page reads one page of f after the cursor.
func (s *Service) page(ctx context.Context, f LogFilter, after uuid.UUID, limit int) (LogPage, error) {
	limit = paging.Limit(limit)
	items, err := s.p.Store.Log(ctx, f, after, limit+1)
	if err != nil {
		return LogPage{}, err
	}
	page := LogPage{Items: items}
	if len(items) > limit {
		page.Items, page.Next = items[:limit], items[limit-1].ID
	}
	return page, nil
}

// asOwnerSees is all as the person who owns their agents may see them:
// another asker shows as Nobody, and in a conversation the owner is no
// member of, the conversation, message and reply are unnamed. Without
// the Members port it names none.
func (s *Service) asOwnerSees(ctx context.Context, person uuid.UUID, all []Invocation) ([]Invocation, error) {
	reads := map[uuid.UUID]bool{}
	for i, inv := range all {
		if inv.AskerID != person {
			all[i].AskerID = Nobody
		}
		in, asked := reads[inv.ChannelID]
		if !asked && s.p.Members != nil {
			members, err := s.p.Members.MembersAmong(ctx, inv.ChannelID, []uuid.UUID{person})
			if err != nil {
				return nil, err
			}
			in = len(members) > 0
			reads[inv.ChannelID] = in
		}
		if !in {
			all[i].ChannelID, all[i].MessageID, all[i].ReplyID, all[i].ThreadRootID = uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, uuid.UUID{}
		}
	}
	return all, nil
}
