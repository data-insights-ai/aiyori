// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package optins is the owner's opt-in to the invocation envelope (docs/explanation/agents.md, "The runtime"): with it and a webhook a service account is
// external, so an opt-in decides the runtime and who may ask the agent
// where it is no member, and an opt-out takes it away with the handles it
// gave.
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
// organization's), with who may ask it as that holds
// (runtime.Envelope.For); false for none.
func (s *Service) EnvelopeFor(ctx context.Context, agent uuid.UUID) (runtime.Envelope, bool, error) {
	_, owner, err := s.ownerOf(ctx, agent)
	if err != nil {
		return runtime.Envelope{}, false, err
	}
	es, err := s.p.Store.EnvelopesOf(ctx, []uuid.UUID{agent})
	if err != nil || len(es) == 0 {
		return runtime.Envelope{}, false, err
	}
	e := es[0]
	e.Askers = e.For(owner)
	return e, true, nil
}

// OptIn opts the agent in to the envelope of version, which must be
// runtime.EnvelopeVersion, for askers, or changes who they are, for its
// owner from a browser session: it lets the agent be asked where it is no
// member, which gives access (ADR 0009). A person's agent takes owner
// (without a choice) or members, the organization's everyone. A choice of
// owner takes the agent's rules' lock, and where it narrows members it
// ends the agent's open calls without membership in its transaction, the
// owner's own too, so no other asker's call outlives it.
func (s *Service) OptIn(ctx context.Context, agent uuid.UUID, version int, askers runtime.Askers) (runtime.Envelope, error) {
	p, owner, err := s.ownerOf(ctx, agent)
	if err != nil {
		return runtime.Envelope{}, err
	}
	if p.ViaKey() {
		return runtime.Envelope{}, fmt.Errorf("%w: an opt-in is given from a browser session", refusals.ErrForbidden)
	}
	if version != runtime.EnvelopeVersion {
		return runtime.Envelope{}, fmt.Errorf("%w: version: %d is the envelope's version", refusals.ErrInvalidInput, runtime.EnvelopeVersion)
	}
	if askers, err = choice(owner, askers); err != nil {
		return runtime.Envelope{}, err
	}
	e := runtime.Envelope{AgentID: agent, Version: version, Askers: askers, OptedInBy: p.UserID, OptedInAt: s.p.Now()}
	put := func(ctx context.Context, tx Store) error {
		if err := tx.PutOptIn(ctx, e); err != nil {
			return err
		}
		return tx.RuntimeChanged(ctx, agent)
	}
	if askers != runtime.AskersOwner {
		return e, s.p.InTx(ctx, put)
	}
	narrowed := handles.Event{Reason: handles.AskersNarrowed, Agent: agent}
	return e, s.p.Revoking(ctx, narrowed, func(ctx context.Context, tx Store, end func(context.Context) error) error {
		before, err := tx.EnvelopesOf(ctx, []uuid.UUID{agent})
		if err != nil {
			return err
		}
		if err := put(ctx, tx); err != nil {
			return err
		}
		if len(before) == 0 || before[0].For(owner) != runtime.AskersMembers {
			return nil
		}
		return end(ctx)
	})
}

// choice is who may ask an agent of owner where it is no member, as the
// caller chose: without a choice owner for a person's agent and everyone
// for the organization's; refusals.ErrInvalidInput for one that does not
// fit the agent.
func choice(owner uuid.UUID, askers runtime.Askers) (runtime.Askers, error) {
	switch {
	case owner == runtime.Nobody && (askers == "" || askers == runtime.AskersEveryone):
		return runtime.AskersEveryone, nil
	case owner == runtime.Nobody:
		return "", fmt.Errorf("%w: askers: the organization's agent is asked by everyone", refusals.ErrInvalidInput)
	case askers == "", askers == runtime.AskersOwner:
		return runtime.AskersOwner, nil
	case askers == runtime.AskersMembers:
		return askers, nil
	}
	return "", fmt.Errorf("%w: askers: a person's agent is asked by its owner or members", refusals.ErrInvalidInput)
}

// OptOut withdraws the agent's opt-in, for its owner, also with a key:
// its runtime turns none, so its open calls without membership close as
// agentUnreachable and their handles end, in the opt-out's transaction.
// Without an opt-in it still ends them, so a retry ends what a failure
// left open, and tells no one.
func (s *Service) OptOut(ctx context.Context, agent uuid.UUID) error {
	if _, _, err := s.ownerOf(ctx, agent); err != nil {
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

// ownerOf is the caller when they own the service account agent, with
// its owner: its person, or an admin for the organization's (Nobody).
// refusals.ErrNotFound for any other account or caller, so an agent
// another owns is not told apart from none.
func (s *Service) ownerOf(ctx context.Context, agent uuid.UUID) (identity.Principal, uuid.UUID, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, uuid.UUID{}, err
	}
	if s.p.Agents == nil {
		return identity.Principal{}, uuid.UUID{}, fmt.Errorf("invocations: built without identity's service accounts")
	}
	all, err := s.p.Agents.AgentsOf(ctx, []uuid.UUID{agent})
	if err != nil {
		return identity.Principal{}, uuid.UUID{}, err
	}
	a := all[agent]
	switch {
	case a.Kind != identity.KindService || a.Keyless || a.Integration || a.Provisioning:
		return identity.Principal{}, uuid.UUID{}, refusals.ErrNotFound
	case a.Owner == runtime.Nobody && p.ActsAsAdmin(), a.Owner != runtime.Nobody && a.Owner == p.UserID:
		return p, a.Owner, nil
	}
	return identity.Principal{}, uuid.UUID{}, refusals.ErrNotFound
}
