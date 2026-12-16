// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The owner's opt-in to the invocation envelope (ADR 0040, "The
// runtime"): with it and a webhook a service account is external.

// EnvelopeFor is the agent's opt-in, for its owner (an admin for the
// organization's); false for none.
func (s *Service) EnvelopeFor(ctx context.Context, agent uuid.UUID) (Envelope, bool, error) {
	if _, err := s.ownerOf(ctx, agent); err != nil {
		return Envelope{}, false, err
	}
	es, err := s.p.Store.EnvelopesOf(ctx, []uuid.UUID{agent})
	if err != nil || len(es) == 0 {
		return Envelope{}, false, err
	}
	return es[0], true, nil
}

// OptIn opts the agent in to the envelope of version, which must be
// EnvelopeVersion, for its owner from a browser session: it lets the
// agent be asked where it is no member, which gives access (ADR 0009).
func (s *Service) OptIn(ctx context.Context, agent uuid.UUID, version int) (Envelope, error) {
	p, err := s.ownerOf(ctx, agent)
	if err != nil {
		return Envelope{}, err
	}
	if p.ViaKey() {
		return Envelope{}, fmt.Errorf("%w: an opt-in is given from a browser session", ErrForbidden)
	}
	if version != EnvelopeVersion {
		return Envelope{}, fmt.Errorf("%w: version: %d is the envelope's version", ErrInvalidInput, EnvelopeVersion)
	}
	e := Envelope{AgentID: agent, Version: version, OptedInBy: p.UserID, OptedInAt: s.p.Now()}
	return e, s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.PutOptIn(ctx, e); err != nil {
			return err
		}
		return tx.RuntimeChanged(ctx, agent)
	})
}

// OptOut withdraws the agent's opt-in, for its owner, also with a key:
// its runtime turns none, so its open calls without membership close as
// agentUnreachable and their handles end, in the opt-out's transaction.
// Without an opt-in it still ends them, so a retry ends what a failure
// left open, and tells no one.
func (s *Service) OptOut(ctx context.Context, agent uuid.UUID) error {
	if _, err := s.ownerOf(ctx, agent); err != nil {
		return err
	}
	_, err := s.revoke(ctx, HandleEvent{Reason: EndRuntimeNone, Agent: agent}, func(ctx context.Context, tx Store) error {
		out, err := tx.OptOut(ctx, agent)
		if err != nil || !out {
			return err
		}
		return tx.RuntimeChanged(ctx, agent)
	})
	return err
}

// ownerOf is the caller when they own the service account agent: its
// person, or an admin for the organization's. ErrNotFound for any other
// account or caller, so an agent another owns is not told apart from
// none.
func (s *Service) ownerOf(ctx context.Context, agent uuid.UUID) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if s.p.Agents == nil {
		return identity.Principal{}, fmt.Errorf("invocations: built without identity's service accounts")
	}
	all, err := s.p.Agents.AgentsOf(ctx, []uuid.UUID{agent})
	if err != nil {
		return identity.Principal{}, err
	}
	a := all[agent]
	switch {
	case a.Kind != identity.KindService || a.Keyless || a.Integration || a.Provisioning:
		return identity.Principal{}, ErrNotFound
	case a.Owner == Nobody && p.ActsAsAdmin(), a.Owner != Nobody && a.Owner == p.UserID:
		return p, nil
	}
	return identity.Principal{}, ErrNotFound
}
