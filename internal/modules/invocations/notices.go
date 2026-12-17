// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// NoticeState is what the caller was told of an agent (ADR 0040, "Askers
// are told"): Host is where an external agent's webhook sends to now,
// empty for any other; Shown the host the caller was last told; Due
// asks the web app to show the notice, on first use and after the host
// changed.
type NoticeState struct {
	AgentID     uuid.UUID
	Host, Shown string
	Due         bool
}

// NoticeFor is the notice of agent for the caller.
func (s *Service) NoticeFor(ctx context.Context, agent uuid.UUID) (NoticeState, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return NoticeState{}, err
	}
	d, err := s.Describe(ctx, agent, identity.KindService)
	if err != nil {
		return NoticeState{}, err
	}
	n, _, err := s.p.Store.NoticeOf(ctx, p.UserID, agent)
	if err != nil {
		return NoticeState{}, err
	}
	return NoticeState{AgentID: agent, Host: d.Host, Shown: n.Host, Due: d.Host != "" && n.Host != d.Host}, nil
}

// NoticeShown records that the caller was told agent sends to host,
// which must be where it sends now (ErrConflict otherwise: the host
// changed since the notice was shown).
func (s *Service) NoticeShown(ctx context.Context, agent uuid.UUID, host string) (NoticeState, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return NoticeState{}, err
	}
	d, err := s.Describe(ctx, agent, identity.KindService)
	if err != nil {
		return NoticeState{}, err
	}
	switch {
	case d.Host == "":
		return NoticeState{}, ErrNotFound
	case host != d.Host:
		return NoticeState{}, fmt.Errorf("%w: host: the agent sends to another host now", ErrConflict)
	}
	if err := s.p.Store.PutNotice(ctx, Notice{PersonID: p.UserID, AgentID: agent, Host: host, ShownAt: s.p.Now()}); err != nil {
		return NoticeState{}, err
	}
	return NoticeState{AgentID: agent, Host: host, Shown: host}, nil
}
