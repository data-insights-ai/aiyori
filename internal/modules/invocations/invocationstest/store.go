// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package invocationstest has in-memory fakes of the invocations module's
// ports, and the StoreContract every Store holds, for its tests and those
// of the modules that need it.
package invocationstest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

type data struct {
	invocations []invocations.Invocation
	policies    []invocations.Policy
	consents    []invocations.Consent
	switches    []invocations.Switch
	notices     []invocations.Notice
	envelopes   []invocations.Envelope
	handles     []invocations.Handle
	// workspace is the workspace's switch for mention without membership.
	workspace bool
	// changed are the events written (Changed).
	changed []uuid.UUID
	// runtimes are the agents of each agent_runtime.changed written
	// (RuntimesChanged).
	runtimes []uuid.UUID
	// locks are the rules' locks taken (Locks).
	locks []invocations.RuleLock
	// stepLocks are the steps' locks taken (StepLocks).
	stepLocks []uuid.UUID
}

func (d data) clone() data {
	return data{
		invocations: slices.Clone(d.invocations), policies: slices.Clone(d.policies), consents: slices.Clone(d.consents),
		switches: slices.Clone(d.switches), notices: slices.Clone(d.notices), envelopes: slices.Clone(d.envelopes),
		handles: slices.Clone(d.handles), workspace: d.workspace, changed: slices.Clone(d.changed),
		runtimes: slices.Clone(d.runtimes), locks: slices.Clone(d.locks),
	}
}

// Store is an in-memory invocations.Store (moduletest.Memory).
type Store struct{ m *moduletest.Memory[data] }

// NewStore returns an empty store.
func NewStore() *Store { return &Store{m: moduletest.NewMemory(data{}, data.clone)} }

// Seeded is a Store that also writes rows as they are, without the
// operations' checks, for the store's contract and the tests that start
// from a given state; the module itself never seeds.
type Seeded interface {
	invocations.Store
	SetPolicy(ctx context.Context, p invocations.Policy) error
	SayYes(ctx context.Context, c invocations.Consent) error
	SwitchOff(ctx context.Context, s invocations.Switch) error
	ShowNotice(ctx context.Context, n invocations.Notice) error
	OptIn(ctx context.Context, e invocations.Envelope) error
}

var _ Seeded = (*Store)(nil)

func (s *Store) lock() func() { return s.m.Lock() }

func (s *Store) data() *data { return s.m.Data() }

// InTx implements invocations.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, invocations.Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[data]) error { return fn(ctx, &Store{m: m}) })
}

// LockHolds implements invocations.Store: transactions run one at a time.
func (s *Store) LockHolds(context.Context) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	return nil
}

// LockRules implements invocations.Store: transactions run one at a
// time, so it waits for nothing. It records l (Locks); unlike the
// database it takes it outside a transaction too, where the chat port's
// tests ask it without chat's.
func (s *Store) LockRules(_ context.Context, l invocations.RuleLock) error {
	defer s.lock()()
	s.data().locks = append(s.data().locks, l)
	return nil
}

// Locks are the rules' locks taken, in order.
func (s *Store) Locks() []invocations.RuleLock {
	defer s.lock()()
	return slices.Clone(s.data().locks)
}

// OpenInvocation implements invocations.Store.
func (s *Store) OpenInvocation(_ context.Context, i invocations.Invocation) error {
	defer s.lock()()
	if slices.ContainsFunc(s.data().invocations, func(o invocations.Invocation) bool { return o.ID == i.ID }) {
		return ErrDuplicate
	}
	s.data().invocations = append(s.data().invocations, i)
	return nil
}

// SetPolicy implements Seeded.
func (s *Store) SetPolicy(_ context.Context, p invocations.Policy) error {
	defer s.lock()()
	if slices.ContainsFunc(s.data().policies, func(o invocations.Policy) bool {
		return o.ChannelID == p.ChannelID && o.AgentID == p.AgentID
	}) {
		return ErrDuplicate
	}
	s.data().policies = append(s.data().policies, p)
	return nil
}

// SayYes implements Seeded.
func (s *Store) SayYes(_ context.Context, c invocations.Consent) error {
	defer s.lock()()
	if slices.ContainsFunc(s.data().consents, func(o invocations.Consent) bool {
		return o.ChannelID == c.ChannelID && o.AgentID == c.AgentID && o.MemberID == c.MemberID
	}) {
		return ErrDuplicate
	}
	c.ErasedAt = time.Time{}
	s.data().consents = append(s.data().consents, c)
	return nil
}

// SwitchOff implements Seeded.
func (s *Store) SwitchOff(_ context.Context, sw invocations.Switch) error {
	defer s.lock()()
	if slices.ContainsFunc(s.data().switches, func(o invocations.Switch) bool { return o.ChannelID == sw.ChannelID }) {
		return ErrDuplicate
	}
	s.data().switches = append(s.data().switches, sw)
	return nil
}

// ShowNotice implements Seeded.
func (s *Store) ShowNotice(_ context.Context, n invocations.Notice) error {
	defer s.lock()()
	if slices.ContainsFunc(s.data().notices, func(o invocations.Notice) bool {
		return o.PersonID == n.PersonID && o.AgentID == n.AgentID
	}) {
		return ErrDuplicate
	}
	s.data().notices = append(s.data().notices, n)
	return nil
}

// OptIn implements Seeded.
func (s *Store) OptIn(_ context.Context, e invocations.Envelope) error {
	defer s.lock()()
	if slices.ContainsFunc(s.data().envelopes, func(o invocations.Envelope) bool { return o.AgentID == e.AgentID }) {
		return ErrDuplicate
	}
	s.data().envelopes = append(s.data().envelopes, kept(e))
	return nil
}

// AskedBy implements invocations.Store.
func (s *Store) AskedBy(_ context.Context, person uuid.UUID) ([]invocations.Invocation, error) {
	defer s.lock()()
	return byCreation(filter(s.data().invocations, func(i invocations.Invocation) bool { return i.AskerID == person })), nil
}

// InvocationsOf implements invocations.Store.
func (s *Store) InvocationsOf(_ context.Context, agents []uuid.UUID) ([]invocations.Invocation, error) {
	defer s.lock()()
	return byCreation(filter(s.data().invocations, func(i invocations.Invocation) bool { return slices.Contains(agents, i.AgentID) })), nil
}

func byCreation(all []invocations.Invocation) []invocations.Invocation {
	slices.SortFunc(all, func(a, b invocations.Invocation) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID))
	})
	return all
}

// ConsentsOf implements invocations.Store.
func (s *Store) ConsentsOf(_ context.Context, person uuid.UUID) ([]invocations.Consent, error) {
	defer s.lock()()
	return sorted(s.data().consents, func(c invocations.Consent) bool { return c.MemberID == person }, orderConsent), nil
}

// PoliciesSetBy implements invocations.Store.
func (s *Store) PoliciesSetBy(_ context.Context, person uuid.UUID) ([]invocations.Policy, error) {
	defer s.lock()()
	return sorted(s.data().policies, func(p invocations.Policy) bool { return p.SetBy == person }, orderPolicy), nil
}

// SwitchesOffBy implements invocations.Store.
func (s *Store) SwitchesOffBy(_ context.Context, person uuid.UUID) ([]invocations.Switch, error) {
	defer s.lock()()
	return sorted(s.data().switches, func(sw invocations.Switch) bool { return sw.OffBy == person }, orderSwitch), nil
}

// NoticesOf implements invocations.Store.
func (s *Store) NoticesOf(_ context.Context, person uuid.UUID) ([]invocations.Notice, error) {
	defer s.lock()()
	return sorted(s.data().notices, func(n invocations.Notice) bool { return n.PersonID == person }, orderNotice), nil
}

// EnvelopesOptedInBy implements invocations.Store.
func (s *Store) EnvelopesOptedInBy(_ context.Context, person uuid.UUID) ([]invocations.Envelope, error) {
	defer s.lock()()
	return sorted(s.data().envelopes, func(e invocations.Envelope) bool { return e.OptedInBy == person }, orderEnvelope), nil
}

// ForgetAskers implements invocations.Store.
func (s *Store) ForgetAskers(_ context.Context, people []uuid.UUID, held records.HeldScope) error {
	defer s.lock()()
	for i, inv := range s.data().invocations {
		if slices.Contains(people, inv.AskerID) && !keeps(held, inv.AskerID, inv.ChannelID) {
			s.data().invocations[i].AskerID = invocations.Nobody
		}
	}
	return nil
}

// ForgetPolicySetters implements invocations.Store.
func (s *Store) ForgetPolicySetters(_ context.Context, people []uuid.UUID, held records.HeldScope) error {
	defer s.lock()()
	for i, p := range s.data().policies {
		if slices.Contains(people, p.SetBy) && !keeps(held, p.SetBy, p.ChannelID) {
			s.data().policies[i].SetBy = invocations.Nobody
		}
	}
	return nil
}

// ForgetSwitchers implements invocations.Store.
func (s *Store) ForgetSwitchers(_ context.Context, people []uuid.UUID, held records.HeldScope) error {
	defer s.lock()()
	for i, sw := range s.data().switches {
		if slices.Contains(people, sw.OffBy) && !keeps(held, sw.OffBy, sw.ChannelID) {
			s.data().switches[i].OffBy = invocations.Nobody
		}
	}
	return nil
}

// EraseConsents implements invocations.Store.
func (s *Store) EraseConsents(_ context.Context, people []uuid.UUID, held records.HeldScope, at time.Time) error {
	defer s.lock()()
	d := s.data()
	d.consents = slices.DeleteFunc(d.consents, func(c invocations.Consent) bool {
		return slices.Contains(people, c.MemberID) && !keeps(held, c.MemberID, c.ChannelID)
	})
	for i, c := range d.consents {
		if slices.Contains(people, c.MemberID) && c.ErasedAt.IsZero() {
			d.consents[i].ErasedAt = at
		}
	}
	return nil
}

// ForgetOptIns implements invocations.Store.
func (s *Store) ForgetOptIns(_ context.Context, person uuid.UUID) error {
	defer s.lock()()
	for i, e := range s.data().envelopes {
		if e.OptedInBy == person {
			s.data().envelopes[i].OptedInBy = invocations.Nobody
		}
	}
	return nil
}

// DeleteNotices implements invocations.Store.
func (s *Store) DeleteNotices(_ context.Context, person uuid.UUID) error {
	defer s.lock()()
	s.data().notices = slices.DeleteFunc(s.data().notices, func(n invocations.Notice) bool { return n.PersonID == person })
	return nil
}

// ForgetAskersBefore implements invocations.Store.
func (s *Store) ForgetAskersBefore(_ context.Context, before time.Time, held records.HeldScope, limit int) (int, error) {
	defer s.lock()()
	n := 0
	for i, inv := range s.data().invocations {
		if n == limit {
			break
		}
		if inv.CreatedAt.Before(before) && inv.AskerID != invocations.Nobody && !keeps(held, inv.AskerID, inv.ChannelID) {
			s.data().invocations[i].AskerID = invocations.Nobody
			n++
		}
	}
	return n, nil
}

func filter[T any](all []T, keep func(T) bool) []T {
	out := []T{}
	for _, v := range all {
		if keep(v) {
			out = append(out, v)
		}
	}
	return out
}

// sorted is what keep keeps of all, in the order by.
func sorted[T any](all []T, keep func(T) bool, by func(a, b T) int) []T {
	out := filter(all, keep)
	slices.SortFunc(out, by)
	return out
}

// The orders of the lists, as the queries' ORDER BY.

func orderConsent(a, b invocations.Consent) int {
	return cmp.Or(a.SaidAt.Compare(b.SaidAt), a.ChannelID.Compare(b.ChannelID), a.AgentID.Compare(b.AgentID))
}

func orderPolicy(a, b invocations.Policy) int {
	return cmp.Or(a.SetAt.Compare(b.SetAt), a.ChannelID.Compare(b.ChannelID), a.AgentID.Compare(b.AgentID))
}

func orderSwitch(a, b invocations.Switch) int {
	return cmp.Or(a.OffAt.Compare(b.OffAt), a.ChannelID.Compare(b.ChannelID))
}

func orderNotice(a, b invocations.Notice) int {
	return cmp.Or(a.ShownAt.Compare(b.ShownAt), a.AgentID.Compare(b.AgentID))
}

func orderEnvelope(a, b invocations.Envelope) int {
	return cmp.Or(a.OptedInAt.Compare(b.OptedInAt), a.AgentID.Compare(b.AgentID))
}

// keeps reports whether held keeps what person did in channel: the
// conversation is held, or a hold names the person as custodian.
func keeps(held records.HeldScope, person, channel uuid.UUID) bool {
	return slices.Contains(held.Channels, channel) || slices.Contains(held.Custodians, person)
}

// NamedPeople implements invocations.Store.
func (s *Store) NamedPeople(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	defer s.lock()()
	d := s.data()
	var named []uuid.UUID
	for _, i := range d.invocations {
		named = append(named, i.AskerID)
	}
	for _, c := range d.consents {
		named = append(named, c.MemberID)
	}
	for _, p := range d.policies {
		named = append(named, p.SetBy)
	}
	for _, sw := range d.switches {
		named = append(named, sw.OffBy)
	}
	slices.SortFunc(named, uuid.UUID.Compare)
	named = slices.Compact(slices.DeleteFunc(named, func(id uuid.UUID) bool { return id.Compare(after) <= 0 }))
	return named[:min(limit, len(named))], nil
}
