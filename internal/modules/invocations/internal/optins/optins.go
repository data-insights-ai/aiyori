// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package optins is the owner's opt-in to the invocation envelope (docs/explanation/agents.md, "The runtime"): with it and a webhook a service account is
// external, so an opt-in decides the runtime, and an opt-out takes it
// away with the handles it gave.
package optins

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// Store keeps the opt-ins: PutOptIn replaces the row of its key, OptOut
// says whether there was one; RuntimeChanged writes the module's
// EventRuntimeChanged for the agent in the transaction of the change and
// refuses to outside one.
type Store interface {
	PutOptIn(ctx context.Context, e runtime.Envelope) error
	OptOut(ctx context.Context, agent uuid.UUID) (bool, error)
	// EnvelopesOf are the envelope opt-ins of the agents that have one,
	// in one query for a list of users.
	EnvelopesOf(ctx context.Context, agents []uuid.UUID) ([]runtime.Envelope, error)
	RuntimeChanged(ctx context.Context, agent uuid.UUID) error
}

// Agents tell who owns a service account and what kind it is (identity):
// only its owner opts it in.
type Agents interface {
	AgentsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]runtime.Agent, error)
}

// Ports are what the opt-ins need.
type Ports struct {
	Store Store
	// InTx runs fn in one transaction, on the store of that transaction.
	InTx func(ctx context.Context, fn func(context.Context, Store) error) error
	// Revoking runs fn in one transaction behind the locks of the rules e
	// revokes, on that transaction's store; end ends the handles e scopes
	// and closes their calls there (revoke.Service.Revoking).
	Revoking func(ctx context.Context, e handles.Event, fn func(ctx context.Context, tx Store, end func(context.Context) error) error) error
	Agents   Agents
	Now      func() time.Time
}

// Service reads and changes the opt-ins.
type Service struct {
	p Ports
}

// New returns the opt-ins on p.
func New(p Ports) *Service { return &Service{p: p} }

// EnvelopeFor is the agent's opt-in, for its owner (an admin for the
// organization's); false for none.
func (s *Service) EnvelopeFor(ctx context.Context, agent uuid.UUID) (runtime.Envelope, bool, error) {
	if _, err := s.ownerOf(ctx, agent); err != nil {
		return runtime.Envelope{}, false, err
	}
	es, err := s.p.Store.EnvelopesOf(ctx, []uuid.UUID{agent})
	if err != nil || len(es) == 0 {
		return runtime.Envelope{}, false, err
	}
	return es[0], true, nil
}

// OptIn opts the agent in to the envelope of version, which must be
// runtime.EnvelopeVersion, for its owner from a browser session: it lets
// the agent be asked where it is no member, which gives access (ADR 0009).
func (s *Service) OptIn(ctx context.Context, agent uuid.UUID, version int) (runtime.Envelope, error) {
	p, err := s.ownerOf(ctx, agent)
	if err != nil {
		return runtime.Envelope{}, err
	}
	if p.ViaKey() {
		return runtime.Envelope{}, fmt.Errorf("%w: an opt-in is given from a browser session", refusals.ErrForbidden)
	}
	if version != runtime.EnvelopeVersion {
		return runtime.Envelope{}, fmt.Errorf("%w: version: %d is the envelope's version", refusals.ErrInvalidInput, runtime.EnvelopeVersion)
	}
	e := runtime.Envelope{AgentID: agent, Version: version, OptedInBy: p.UserID, OptedInAt: s.p.Now()}
	return e, s.p.InTx(ctx, func(ctx context.Context, tx Store) error {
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
	e := handles.Event{Reason: handles.RuntimeNone, Agent: agent}
	return s.p.Revoking(ctx, e, func(ctx context.Context, tx Store, end func(context.Context) error) error {
		out, err := tx.OptOut(ctx, agent)
		if err == nil && out {
			err = tx.RuntimeChanged(ctx, agent)
		}
		if err != nil {
			return err
		}
		return end(ctx)
	})
}

// ownerOf is the caller when they own the service account agent: its
// person, or an admin for the organization's. refusals.ErrNotFound for
// any other account or caller, so an agent another owns is not told
// apart from none.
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
		return identity.Principal{}, refusals.ErrNotFound
	case a.Owner == runtime.Nobody && p.ActsAsAdmin(), a.Owner != runtime.Nobody && a.Owner == p.UserID:
		return p, nil
	}
	return identity.Principal{}, refusals.ErrNotFound
}
