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
	"github.com/data-insights-ai/aiyori/internal/module"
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
	DisplayName, Initials string
	// Owner is the person it belongs to, Nobody for the organization's.
	Owner    uuid.UUID
	Disabled bool
	// Runtime is hosted or external, as the API shows it; Askable: an
	// external one is asked where it is no member; Host is where its
	// webhook sends to.
	Runtime    identity.Runtime
	Askable    bool
	Host       string
	Addressing []Addressing
	// Hosted is a hosted agent as its module gives it, with its
	// settings; nil for an external one.
	Hosted *module.HostedAgent
	// Grant is what a call where it is no member reads by default; nil
	// for an external agent that is not askable.
	Grant *grants.Grant
	// LogVisible: the caller reads its invocations, as an admin or its
	// owner.
	LogVisible bool
}

// Sources are the old operations' services, each deciding by its own
// rule what the caller sees.
type Sources struct {
	// Assistants are the assistants the caller sees (listAssistants) and
	// one of them by id (getAssistant): none without the assistant module
	// or while it is switched off (module.Core.Agents).
	Assistants Assistants
	// Own are the caller's own service accounts (listMyServiceAccounts),
	// a few at most (serviceaccounts.MaxOwned).
	Own func(ctx context.Context) ([]identity.User, error)
	// Every is a page of at most limit service accounts after cursor, by
	// name, and the next cursor, empty after the last (listUsers with
	// kind service); Account is one account by id as that list shows it.
	// Both are identity.ErrForbidden for a caller without admin rights
	// there.
	Every   func(ctx context.Context, cursor string, limit int) ([]identity.User, string, error)
	Account func(ctx context.Context, id uuid.UUID) (identity.User, error)
	// Describe tells what the service accounts are (identity.Runtimes):
	// only agents are listed, never a workflow's or a system account.
	Describe func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Described, error)
}

// Assistants are the hosted agents the caller sees and one of them by id
// (module.Agents, the assistant module's).
type Assistants interface {
	Visible(ctx context.Context) ([]module.HostedAgent, error)
	VisibleOne(ctx context.Context, id uuid.UUID) (module.HostedAgent, bool, error)
}

// Sealer seals a page cursor bound to its use, so the caller can neither
// read nor forge it.
type Sealer interface {
	Seal(ctx context.Context, plain []byte, binding ...string) ([]byte, error)
	Open(ctx context.Context, sealed []byte, binding ...string) ([]byte, error)
}

// Service lists the agents.
type Service struct {
	src     Sources
	cursors Sealer
}

// New returns the list on src, its cursors sealed by cursors.
func New(src Sources, cursors Sealer) *Service { return &Service{src: src, cursors: cursors} }

// List is a page of at most limit agents the caller sees after cursor,
// and the cursor of the next page, empty after the last: the assistants
// by name, then the service accounts, an admin's in identity's order, a
// member's own by name. A page ends in either part. The assistants and a
// member's own accounts are read whole each page, as their old lists
// are; an admin's accounts a page of identity's list at a time.
func (s *Service) List(ctx context.Context, cursor string, limit int) ([]Agent, string, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, "", err
	}
	at, err := s.open(ctx, p, cursor)
	if err != nil {
		return nil, "", err
	}
	var out []Agent
	if at.part == partAssistants {
		hosted, err := s.assistants(ctx, p)
		if err != nil {
			return nil, "", err
		}
		rest := after(hosted, at)
		if len(rest) > limit {
			next, err := s.seal(ctx, p, keyOf(partAssistants, rest[limit-1]))
			return rest[:limit], next, err
		}
		out, at = rest, place{part: partServices}
	}
	services, next, err := s.services(ctx, p, at, limit-len(out))
	return append(out, services...), next, err
}

// Get is one agent List shows the caller, looked up by id in its source;
// invocations.ErrNotFound for any other.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Agent, error) {
	return s.get(ctx, id, identity.ScopeAssistantRead, identity.ScopeIdentityRead)
}

// Managed is Get for an operation that changes the agent: looked up with
// the write scope of its runtime, as the operation it replaced was, so a
// key needs no read scope beside it.
func (s *Service) Managed(ctx context.Context, id uuid.UUID) (Agent, error) {
	return s.get(ctx, id, identity.ScopeAssistantWrite, identity.ScopeIdentityWrite)
}

// get is one agent by id, the hosted one asked with hosted's scope, the
// external one with external's.
func (s *Service) get(ctx context.Context, id uuid.UUID, hosted, external string) (Agent, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Agent{}, err
	}
	if as, err := p.Doing(hosted); err == nil && s.src.Assistants != nil {
		h, ok, err := s.src.Assistants.VisibleOne(identity.WithPrincipal(ctx, as), id)
		switch {
		case err != nil:
			return Agent{}, err
		case ok:
			return Hosted(p, h), nil
		}
	}
	as, err := p.Doing(external)
	if err != nil {
		return Agent{}, invocations.ErrNotFound
	}
	ctx = identity.WithPrincipal(ctx, as)
	u, err := s.src.Account(ctx, id)
	if errors.Is(err, identity.ErrForbidden) {
		u, err = s.own(ctx, id)
	}
	switch {
	case errors.Is(err, identity.ErrNotFound) || err == nil && u.Kind != identity.KindService:
		return Agent{}, invocations.ErrNotFound
	case err != nil:
		return Agent{}, err
	}
	return s.External(ctx, u)
}

// External is the service account u as the list shows it to the caller;
// invocations.ErrNotFound for a workflow's or a system account, which
// is no agent.
func (s *Service) External(ctx context.Context, u identity.User) (Agent, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Agent{}, err
	}
	agents, err := s.serviceAgents(ctx, p, []identity.User{u})
	switch {
	case err != nil:
		return Agent{}, err
	case len(agents) == 0:
		return Agent{}, invocations.ErrNotFound
	}
	return agents[0], nil
}

// own is one of the caller's own service accounts by id.
func (s *Service) own(ctx context.Context, id uuid.UUID) (identity.User, error) {
	owned, err := s.src.Own(ctx)
	if err != nil {
		return identity.User{}, err
	}
	i := slices.IndexFunc(owned, func(u identity.User) bool { return u.ID == id })
	if i < 0 {
		return identity.User{}, identity.ErrNotFound
	}
	return owned[i], nil
}

// assistants are what listAssistants shows the caller, asked as that
// operation, by name: a key without assistant:read sees none, and an
// admin's key acts as admin there only with assistant:admin-read.
func (s *Service) assistants(ctx context.Context, p identity.Principal) ([]Agent, error) {
	as, err := p.Doing(identity.ScopeAssistantRead)
	if err != nil || s.src.Assistants == nil {
		return nil, nil //nolint:nilerr // a key without the scope sees none, as listAssistants refuses it
	}
	hosted, err := s.src.Assistants.Visible(identity.WithPrincipal(ctx, as))
	if err != nil {
		return nil, err
	}
	out := make([]Agent, len(hosted))
	for i, h := range hosted {
		out[i] = Hosted(p, h)
	}
	return byName(out), nil
}

// Hosted is a hosted agent as the list shows it to p.
func Hosted(p identity.Principal, h module.HostedAgent) Agent {
	return agent(p, Agent{
		ID: h.ID, DisplayName: h.DisplayName, Initials: h.Initials,
		Owner: h.Owner, Disabled: h.Disabled, Runtime: identity.RuntimeHosted, Hosted: &h,
	})
}

// services are up to n of what listUsers with kind service shows an
// admin, and listMyServiceAccounts anyone else, from at on, asked as
// those operations: a key without identity:read sees none, and
// everyone's only with identity:admin-read.
func (s *Service) services(ctx context.Context, p identity.Principal, at place, n int) ([]Agent, string, error) {
	as, err := p.Doing(identity.ScopeIdentityRead)
	if err != nil {
		return nil, "", nil //nolint:nilerr // a key without the scope sees none, as the old operations refuse it
	}
	if n <= 0 {
		// The page is full of assistants; the service accounts follow.
		next, err := s.seal(ctx, p, at)
		return nil, next, err
	}
	ctx = identity.WithPrincipal(ctx, as)
	if at.part != partOwn {
		users, next, err := s.src.Every(ctx, at.every, n)
		switch {
		case errors.Is(err, identity.ErrForbidden) && at.part == partEvery:
			// An admin's cursor of someone who is no admin any more.
			return nil, "", invalidCursor()
		case errors.Is(err, identity.ErrForbidden):
			at = place{part: partOwn}
		case err != nil:
			return nil, "", fmt.Errorf("list the service accounts: %w", err)
		default:
			agents, err := s.serviceAgents(ctx, p, users)
			if err != nil || next == "" {
				return agents, "", err
			}
			sealed, err := s.seal(ctx, p, place{part: partEvery, every: next})
			return agents, sealed, err
		}
	}
	owned, err := s.src.Own(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("list your service accounts: %w", err)
	}
	agents, err := s.serviceAgents(ctx, p, owned)
	if err != nil {
		return nil, "", err
	}
	rest := after(byName(agents), at)
	if len(rest) <= n {
		return rest, "", nil
	}
	next, err := s.seal(ctx, p, keyOf(partOwn, rest[n-1]))
	return rest[:n], next, err
}

// serviceAgents are those of users that are agents, as the list shows
// them; a workflow's and a system account are left out.
func (s *Service) serviceAgents(ctx context.Context, p identity.Principal, users []identity.User) ([]Agent, error) {
	ids := make([]uuid.UUID, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	described, err := s.src.Describe(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("describe the agents: %w", err)
	}
	out := make([]Agent, 0, len(users))
	for _, u := range users {
		d, ok := described[u.ID]
		if !ok {
			// Without the module that describes them, every one is an agent.
			d = identity.Described{Party: identity.PartyAgent, Runtime: identity.RuntimeExternal}
		}
		if !d.Agent() {
			continue
		}
		a := Agent{
			ID: u.ID, DisplayName: u.DisplayName, Owner: invocations.Nobody,
			Disabled: u.Disabled, Runtime: identity.RuntimeExternal, Askable: d.Askable, Host: d.Host,
		}
		if u.OwnerID != nil {
			a.Owner = *u.OwnerID
		}
		out = append(out, agent(p, a))
	}
	return out, nil
}

// agent fills in what a's runtime and the caller p make of it: how it
// is asked, its default grant and whether p reads its log, as an admin
// in the agents' area (listAgentInvocations) or its owner.
func agent(p identity.Principal, a Agent) Agent {
	a.Addressing = []Addressing{Membership}
	call := runtime.None
	switch {
	case a.Runtime == identity.RuntimeHosted:
		a.Addressing, call = append(a.Addressing, Direct, Mention), runtime.Hosted
	case a.Askable:
		a.Addressing, call = append(a.Addressing, Mention), runtime.External
	}
	if g, ok := grants.Default(call); ok {
		a.Grant = &g
	}
	// As listAgentInvocations decides (agent:read): a key's admin rights
	// there are its agent area's, whichever scope it called this with.
	a.LogVisible = p.ForOperation(identity.ScopeAgentRead).ActsAsAdmin() || a.Owner != invocations.Nobody && a.Owner == p.UserID
	return a
}

// byName orders agents by name whatever its case, then by id, a stable
// order a cursor continues.
func byName(agents []Agent) []Agent {
	slices.SortFunc(agents, compare)
	return agents
}

func compare(a, b Agent) int {
	return cmp.Or(strings.Compare(strings.ToLower(a.DisplayName), strings.ToLower(b.DisplayName)), a.ID.Compare(b.ID))
}

// after are the agents behind at's key, all without one.
func after(agents []Agent, at place) []Agent {
	if at.key == (Agent{}).ID && at.name == "" {
		return agents
	}
	key := Agent{ID: at.key, DisplayName: at.name}
	i := slices.IndexFunc(agents, func(a Agent) bool { return compare(a, key) > 0 })
	if i < 0 {
		return nil
	}
	return agents[i:]
}
