// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package notices tells an asker where an external agent sends what it
// reads (docs/explanation/agents.md, "Askers are told"): the host each person was last
// told, and whether they are due to be told again.
package notices

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
)

// Notice is the host a person was last told an external agent sends to.
type Notice struct {
	PersonID, AgentID uuid.UUID
	Host              string
	ShownAt           time.Time
}

// NoticeState is what the caller was told of an agent: Host is where an
// external agent's webhook sends to now, empty for any other; Shown the
// host the caller was last told; Due asks the web app to show the
// notice, on first use and after the host changed.
type NoticeState struct {
	AgentID     uuid.UUID
	Host, Shown string
	Due         bool
}

// Store keeps the notices; PutNotice replaces the row of its key.
type Store interface {
	NoticeOf(ctx context.Context, person, agent uuid.UUID) (Notice, bool, error)
	PutNotice(ctx context.Context, n Notice) error
}

// Ports are what the notices need.
type Ports struct {
	Store Store
	// Host is where an external agent's webhook sends to now, empty for
	// any other agent.
	Host func(ctx context.Context, agent uuid.UUID) (string, error)
	Now  func() time.Time
}

// Service reads and records the notices.
type Service struct {
	p Ports
}

// New returns the notices on p.
func New(p Ports) *Service { return &Service{p: p} }

// NoticeFor is the notice of agent for the caller.
func (s *Service) NoticeFor(ctx context.Context, agent uuid.UUID) (NoticeState, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return NoticeState{}, err
	}
	host, err := s.p.Host(ctx, agent)
	if err != nil {
		return NoticeState{}, err
	}
	n, _, err := s.p.Store.NoticeOf(ctx, p.UserID, agent)
	if err != nil {
		return NoticeState{}, err
	}
	return NoticeState{AgentID: agent, Host: host, Shown: n.Host, Due: host != "" && n.Host != host}, nil
}

// NoticeShown records that the caller was told agent sends to host,
// which must be where it sends now (refusals.ErrConflict otherwise: the
// host changed since the notice was shown).
func (s *Service) NoticeShown(ctx context.Context, agent uuid.UUID, host string) (NoticeState, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return NoticeState{}, err
	}
	now, err := s.p.Host(ctx, agent)
	if err != nil {
		return NoticeState{}, err
	}
	switch {
	case now == "":
		return NoticeState{}, refusals.ErrNotFound
	case host != now:
		return NoticeState{}, fmt.Errorf("%w: host: the agent sends to another host now", refusals.ErrConflict)
	}
	if err := s.p.Store.PutNotice(ctx, Notice{PersonID: p.UserID, AgentID: agent, Host: host, ShownAt: s.p.Now()}); err != nil {
		return NoticeState{}, err
	}
	return NoticeState{AgentID: agent, Host: host, Shown: host}, nil
}
