// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calllog

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Filter narrows the log: to the agents of Agents unless it is nil, and
// to one conversation unless Channel is the nil id.
type Filter struct {
	Agents  []uuid.UUID
	Channel uuid.UUID
}

// Page is one page of the log, newest first; Next is the cursor of the
// next, the nil id after the last.
type Page struct {
	Items []Invocation
	Next  uuid.UUID
}

// Store reads the log and adds what a call cost.
type Store interface {
	// Log lists invocations newest first, after the invocation after (the
	// nil id from the newest), at most limit.
	Log(ctx context.Context, f Filter, after uuid.UUID, limit int) ([]Invocation, error)
	// AddCost adds a hosted run's cost to the invocation of its reply.
	AddCost(ctx context.Context, reply uuid.UUID, cost float64) error
}

// Members say who of ids is in a conversation (chat's MembersAmong): an
// owner reads their agent's invocations only where they are a member.
type Members interface {
	MembersAmong(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Ports are what the log's readers need.
type Ports struct {
	Store   Store
	Members Members
	// Owned are the agents a person owns.
	Owned func(ctx context.Context, person uuid.UUID) ([]uuid.UUID, error)
}

// Service reads the log for admins and agents' owners.
type Service struct {
	p Ports
}

// New returns the log's readers on p.
func New(p Ports) *Service { return &Service{p: p} }

// AdminLog is every invocation, by ids, for an admin (docs/explanation/agents.md, "Who sees
// it"), narrowed to one agent or one conversation when they are set.
func (s *Service) AdminLog(ctx context.Context, agent, channel, after uuid.UUID, limit int) (Page, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Page{}, err
	}
	if !p.ActsAsAdmin() {
		return Page{}, refusals.ErrForbidden
	}
	f := Filter{Channel: channel}
	if agent != (uuid.UUID{}) {
		f.Agents = []uuid.UUID{agent}
	}
	return s.page(ctx, f, after, limit)
}

// OwnerLog is the invocations of an agent the caller owns, as its owner
// may see them (AsOwnerSees): only where they are a member, and who else
// asked is someone else's data. A page is one read of the log, so it may
// hold fewer than the limit; its cursor leads on from the last row read.
// refusals.ErrNotFound for an agent the caller does not own.
func (s *Service) OwnerLog(ctx context.Context, agent, after uuid.UUID, limit int) (Page, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Page{}, err
	}
	owned, err := s.p.Owned(ctx, p.UserID)
	if err != nil {
		return Page{}, err
	}
	if !slices.Contains(owned, agent) {
		return Page{}, refusals.ErrNotFound
	}
	page, err := s.page(ctx, Filter{Agents: []uuid.UUID{agent}}, after, limit)
	if err != nil {
		return Page{}, err
	}
	page.Items, err = s.AsOwnerSees(ctx, p.UserID, page.Items)
	return page, err
}

// Spent adds what a hosted run cost to the invocation of its reply, open
// or closed: each attempt of a run is paid, so its costs add up. A reply
// of none changes nothing.
func (s *Service) Spent(ctx context.Context, replyID uuid.UUID, cost float64) error {
	if cost <= 0 {
		return nil
	}
	return s.p.Store.AddCost(ctx, replyID, cost)
}

// page reads one page of f after the cursor.
func (s *Service) page(ctx context.Context, f Filter, after uuid.UUID, limit int) (Page, error) {
	limit = paging.Limit(limit)
	items, err := s.p.Store.Log(ctx, f, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: items}
	if len(items) > limit {
		page.Items, page.Next = items[:limit], items[limit-1].ID
	}
	return page, nil
}

// AsOwnerSees is all as the person who owns their agents may see them
// (docs/explanation/agents.md, "Who sees it"): only the invocations in conversations they
// are a member of, another asker shown as Nobody. The others are left
// out, not shown with blank ids, since that a call happened there is
// already more than they read. Without the Members port it keeps none.
func (s *Service) AsOwnerSees(ctx context.Context, person uuid.UUID, all []Invocation) ([]Invocation, error) {
	reads := map[uuid.UUID]bool{}
	kept := all[:0]
	for _, inv := range all {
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
			continue
		}
		if inv.AskerID != person {
			inv.AskerID = runtime.Nobody
		}
		kept = append(kept, inv)
	}
	return kept, nil
}
