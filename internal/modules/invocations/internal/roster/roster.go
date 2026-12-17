// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package roster lists every agent the caller sees, whatever its runtime
// (ADR 0040, step 2): the assistants and the service accounts the old
// operations show (listAssistants, listMyServiceAccounts, listUsers with
// kind service), each asked as that operation would be, so it shows
// nobody an agent they would hide. It adds what an agent is as an
// agent: its runtime, how it is asked, its default grant and whether the
// caller reads its log.
package roster

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// Addressing is one way an agent is asked.
type Addressing string

// The ways.
const (
	// Membership: as a member, wherever it is one.
	Membership Addressing = "membership"
	// Direct: an assistant answers every message of its direct
	// conversations.
	Direct Addressing = "direct"
	// Mention: by a mention where it is no member.
	Mention Addressing = "mention"
)

// Agent is one agent as the list shows it.
type Agent struct {
	ID                    uuid.UUID
	Kind                  identity.Kind
	DisplayName, Initials string
	// Owner is the person it belongs to, Nobody for the organization's.
	Owner      uuid.UUID
	Disabled   bool
	Runtime    runtime.Runtime
	Addressing []Addressing
	// Grant is what a call where it is no member reads by default; nil
	// for runtime none.
	Grant *grants.Grant
	// LogVisible: the caller reads its invocations, as an admin or its
	// owner.
	LogVisible bool
}

// Sources are the old operations' services, each deciding by its own
// rule what the caller sees.
type Sources struct {
	// Assistants are the assistants the caller sees (listAssistants);
	// false without the assistant module or while it is switched off.
	Assistants func(ctx context.Context) ([]invocations.Hosted, bool, error)
	// Own are the caller's own service accounts (listMyServiceAccounts).
	Own func(ctx context.Context) ([]identity.User, error)
	// Every is one page of every service account after cursor and the
	// next cursor, empty after the last (listUsers with kind service);
	// identity.ErrForbidden for a caller without admin rights there.
	Every func(ctx context.Context, cursor string) ([]identity.User, string, error)
	// Runtimes derive the service accounts' runtimes (identity.Runtimes).
	Runtimes func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Runtime, error)
}

// Service lists the agents.
type Service struct{ src Sources }

// New returns the list on src.
func New(src Sources) *Service { return &Service{src: src} }

// List is every agent the caller sees: the assistants, then the service
// accounts, each by display name.
func (s *Service) List(ctx context.Context) ([]Agent, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	hosted, err := s.assistants(ctx, p)
	if err != nil {
		return nil, err
	}
	services, err := s.services(ctx, p)
	if err != nil {
		return nil, err
	}
	return append(hosted, services...), nil
}

// Get is one agent List shows the caller; invocations.ErrNotFound for
// any other.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Agent, error) {
	all, err := s.List(ctx)
	if err != nil {
		return Agent{}, err
	}
	i := slices.IndexFunc(all, func(a Agent) bool { return a.ID == id })
	if i < 0 {
		return Agent{}, invocations.ErrNotFound
	}
	return all[i], nil
}

// assistants are what listAssistants shows the caller, asked as that
// operation: a key without assistant:read sees none, and an admin's key
// acts as admin there only with assistant:admin-read.
func (s *Service) assistants(ctx context.Context, p identity.Principal) ([]Agent, error) {
	as, err := p.Doing(identity.ScopeAssistantRead)
	if err != nil || s.src.Assistants == nil {
		return nil, nil //nolint:nilerr // a key without the scope sees none, as listAssistants refuses it
	}
	hosted, ok, err := s.src.Assistants(identity.WithPrincipal(ctx, as))
	if err != nil || !ok {
		return nil, err
	}
	out := make([]Agent, len(hosted))
	for i, h := range hosted {
		out[i] = agent(p, Agent{
			ID: h.ID, Kind: identity.KindAssistant, DisplayName: h.DisplayName, Initials: h.Initials,
			Owner: h.Owner, Disabled: h.Disabled, Runtime: runtime.Hosted,
		})
	}
	return byName(out), nil
}

// services are what listUsers with kind service shows an admin, and
// listMyServiceAccounts anyone else, asked as those operations: a key
// without identity:read sees none, and everyone's only with
// identity:admin-read.
func (s *Service) services(ctx context.Context, p identity.Principal) ([]Agent, error) {
	as, err := p.Doing(identity.ScopeIdentityRead)
	if err != nil {
		return nil, nil //nolint:nilerr // a key without the scope sees none, as the old operations refuse it
	}
	ctx = identity.WithPrincipal(ctx, as)
	users, err := s.every(ctx)
	if errors.Is(err, identity.ErrForbidden) {
		users, err = s.src.Own(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("list the service accounts: %w", err)
	}
	ids := make([]uuid.UUID, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	runtimes, err := s.src.Runtimes(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("derive the runtimes: %w", err)
	}
	out := make([]Agent, len(users))
	for i, u := range users {
		a := Agent{
			ID: u.ID, Kind: u.Kind, DisplayName: u.DisplayName, Owner: invocations.Nobody,
			Disabled: u.Disabled, Runtime: runtime.Runtime(cmp.Or(runtimes[u.ID], identity.RuntimeNone)),
		}
		if u.OwnerID != nil {
			a.Owner = *u.OwnerID
		}
		out[i] = agent(p, a)
	}
	return byName(out), nil
}

// every reads every page of Every.
func (s *Service) every(ctx context.Context) ([]identity.User, error) {
	var all []identity.User
	cursor := ""
	for {
		page, next, err := s.src.Every(ctx, cursor)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if next == "" {
			return all, nil
		}
		cursor = next
	}
}

// agent fills in what a's runtime and the caller p make of it: how it
// is asked, its default grant and whether p reads its log, as an admin
// in the agents' area (listAgentInvocations) or its owner.
func agent(p identity.Principal, a Agent) Agent {
	a.Addressing = []Addressing{Membership}
	switch a.Runtime {
	case runtime.Hosted:
		a.Addressing = append(a.Addressing, Direct, Mention)
	case runtime.External:
		a.Addressing = append(a.Addressing, Mention)
	}
	if g, ok := grants.Default(a.Runtime); ok {
		a.Grant = &g
	}
	a.LogVisible = p.ActsAsAdmin() || a.Owner != invocations.Nobody && a.Owner == p.UserID
	return a
}

func byName(agents []Agent) []Agent {
	slices.SortStableFunc(agents, func(a, b Agent) int {
		return strings.Compare(strings.ToLower(a.DisplayName), strings.ToLower(b.DisplayName))
	})
	return agents
}
