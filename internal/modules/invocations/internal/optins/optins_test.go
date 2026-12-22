// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package optins_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/optins"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// store keeps the opt-ins and records what a transaction did.
type store struct {
	in  map[uuid.UUID]runtime.Envelope
	did []string
}

func (s *store) PutOptIn(_ context.Context, e runtime.Envelope) error {
	s.in[e.AgentID] = e
	s.did = append(s.did, "in")
	return nil
}

func (s *store) OptOut(_ context.Context, agent uuid.UUID) (bool, error) {
	_, ok := s.in[agent]
	delete(s.in, agent)
	s.did = append(s.did, "out")
	return ok, nil
}

func (s *store) EnvelopesOf(_ context.Context, agents []uuid.UUID) ([]runtime.Envelope, error) {
	var out []runtime.Envelope
	for _, a := range agents {
		if e, ok := s.in[a]; ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *store) RuntimeChanged(context.Context, uuid.UUID) error {
	s.did = append(s.did, "told")
	return nil
}

// agents are identity's service accounts.
type agents map[uuid.UUID]runtime.Agent

func (a agents) AgentsOf(context.Context, []uuid.UUID) (map[uuid.UUID]runtime.Agent, error) {
	return a, nil
}

func as(t *testing.T, p identity.Principal) context.Context {
	return identity.WithPrincipal(t.Context(), p)
}

// Only an agent's owner opts it in, from a browser session and to this
// version; an opt-out tells the directory and then ends the handles the
// runtime gave, in the revocation's transaction.
func TestOnlyTheOwnerOptsInAndOutTakesTheHandles(t *testing.T) {
	owner, agent := uuid.NewV7(), uuid.NewV7()
	st := &store{in: map[uuid.UUID]runtime.Envelope{}}
	var ended handles.Event
	s := optins.New(optins.Ports{
		Store: st,
		InTx:  func(ctx context.Context, fn func(context.Context, optins.Store) error) error { return fn(ctx, st) },
		Revoking: func(ctx context.Context, e handles.Event, fn func(context.Context, optins.Store, func(context.Context) error) error) error {
			return fn(ctx, st, func(context.Context) error {
				ended = e
				st.did = append(st.did, "end")
				return nil
			})
		},
		Agents: agents{agent: {Account: runtime.Account{Kind: identity.KindService}, Owner: owner}},
		Now:    time.Now,
	})
	session := identity.Principal{UserID: owner, Role: identity.RoleMember, SessionID: uuid.NewV7()}
	_, err := s.OptIn(as(t, identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember, SessionID: uuid.NewV7()}), agent, runtime.EnvelopeVersion, "")
	if !errors.Is(err, refusals.ErrNotFound) {
		t.Errorf("another person: %v", err)
	}
	_, err = s.OptIn(as(t, identity.Principal{UserID: owner, Role: identity.RoleMember, KeyID: uuid.NewV7()}), agent, runtime.EnvelopeVersion, "")
	if !errors.Is(err, refusals.ErrForbidden) {
		t.Errorf("with a key: %v", err)
	}
	_, err = s.OptIn(as(t, session), agent, runtime.EnvelopeVersion+1, "")
	if !errors.Is(err, refusals.ErrInvalidInput) {
		t.Errorf("another version: %v", err)
	}
	if _, err := s.OptIn(as(t, session), agent, runtime.EnvelopeVersion, ""); err != nil {
		t.Fatal(err)
	}
	e, ok, err := s.EnvelopeFor(as(t, session), agent)
	if err != nil || !ok || e.OptedInBy != owner {
		t.Errorf("the opt-in: %+v %v, %v", e, ok, err)
	}
	st.did = nil
	err = s.OptOut(as(t, session), agent)
	if err != nil || !slices.Equal(st.did, []string{"out", "told", "end"}) || ended.Reason != handles.RuntimeNone || ended.Agent != agent {
		t.Errorf("the opt-out: %v %+v, %v", st.did, ended, err)
	}
}

// A person's agent is asked by its owner (without a choice) or members,
// the organization's by everyone; a choice that does not fit the agent is
// invalid input, and what an organization's row keeps reads as everyone.
func TestTheChoiceOfAskersFitsTheAgent(t *testing.T) {
	owner, mine, ours := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	st := &store{in: map[uuid.UUID]runtime.Envelope{}}
	s := optins.New(optins.Ports{
		Store: st,
		InTx:  func(ctx context.Context, fn func(context.Context, optins.Store) error) error { return fn(ctx, st) },
		Revoking: func(ctx context.Context, _ handles.Event, fn func(context.Context, optins.Store, func(context.Context) error) error) error {
			return fn(ctx, st, func(context.Context) error { return nil })
		},
		Agents: agents{
			mine: {Account: runtime.Account{Kind: identity.KindService}, Owner: owner},
			ours: {Account: runtime.Account{Kind: identity.KindService}},
		},
		Now: time.Now,
	})
	person := as(t, identity.Principal{UserID: owner, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	admin := as(t, identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	for _, c := range []struct {
		ctx    context.Context
		agent  uuid.UUID
		chosen runtime.Askers
		want   runtime.Askers
	}{
		{person, mine, "", runtime.AskersOwner},
		{person, mine, runtime.AskersOwner, runtime.AskersOwner},
		{person, mine, runtime.AskersMembers, runtime.AskersMembers},
		{person, mine, runtime.AskersEveryone, ""},
		{person, mine, runtime.AskersNobody, ""},
		{person, mine, "anyone", ""},
		{admin, ours, "", runtime.AskersEveryone},
		{admin, ours, runtime.AskersEveryone, runtime.AskersEveryone},
		{admin, ours, runtime.AskersOwner, ""},
		{admin, ours, runtime.AskersMembers, ""},
	} {
		e, err := s.OptIn(c.ctx, c.agent, runtime.EnvelopeVersion, c.chosen)
		switch {
		case c.want == "" && !errors.Is(err, refusals.ErrInvalidInput):
			t.Errorf("%q: %v", c.chosen, err)
		case c.want != "" && (err != nil || e.Askers != c.want || st.in[c.agent].Askers != c.want):
			t.Errorf("%q: %+v, kept %+v, %v", c.chosen, e, st.in[c.agent], err)
		}
	}
	st.in[ours] = runtime.Envelope{AgentID: ours, Version: runtime.EnvelopeVersion, Askers: runtime.AskersMembers}
	e, ok, err := s.EnvelopeFor(admin, ours)
	if err != nil || !ok || e.Askers != runtime.AskersEveryone {
		t.Errorf("the organization's: %+v %v, %v", e, ok, err)
	}
}

// Only owner after members narrows, and ends the agent's open calls
// without membership in the change's transaction; a first choice of owner
// or owner again ends none, and members widens without the agent's lock.
func TestNarrowingToTheOwnerEndsTheAgentsCalls(t *testing.T) {
	owner, agent := uuid.NewV7(), uuid.NewV7()
	st := &store{in: map[uuid.UUID]runtime.Envelope{}}
	var revoked []handles.Event
	s := optins.New(optins.Ports{
		Store: st,
		InTx: func(ctx context.Context, fn func(context.Context, optins.Store) error) error {
			st.did = append(st.did, "tx")
			return fn(ctx, st)
		},
		Revoking: func(ctx context.Context, e handles.Event, fn func(context.Context, optins.Store, func(context.Context) error) error) error {
			revoked = append(revoked, e)
			return fn(ctx, st, func(context.Context) error {
				st.did = append(st.did, "end")
				return nil
			})
		},
		Agents: agents{agent: {Account: runtime.Account{Kind: identity.KindService}, Owner: owner}},
		Now:    time.Now,
	})
	ctx := as(t, identity.Principal{UserID: owner, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	for _, c := range []struct {
		chosen runtime.Askers
		did    []string
	}{
		{runtime.AskersOwner, []string{"in", "told"}},
		{runtime.AskersOwner, []string{"in", "told"}},
		{runtime.AskersMembers, []string{"tx", "in", "told"}},
		{runtime.AskersOwner, []string{"in", "told", "end"}},
	} {
		st.did = nil
		_, err := s.OptIn(ctx, agent, runtime.EnvelopeVersion, c.chosen)
		if err != nil || !slices.Equal(st.did, c.did) {
			t.Errorf("%q: %v, %v", c.chosen, st.did, err)
		}
	}
	want := handles.Event{Reason: handles.AskersNarrowed, Agent: agent}
	if len(revoked) != 3 || revoked[2] != want {
		t.Errorf("revoked %+v", revoked)
	}
}
