// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// BillingStore is an in-memory billing.Store. Spend and usage are summed
// from Runs.
type BillingStore struct {
	mu      sync.Mutex
	policy  billing.Policy
	search  embeddings.SearchModel
	keys    map[uuid.UUID]billing.Key
	sealed  map[uuid.UUID][]byte
	persons map[uuid.UUID]billing.PersonLimit
	runs    *Runs
	events  []assistant.Event
}

// Events are the events of the key writes so far, oldest first.
func (s *BillingStore) Events() []assistant.Event {
	defer s.lock()()
	return slices.Clone(s.events)
}

// NewBillingStore returns a store under the policy organization, summing
// the spend of runs.
func NewBillingStore(runs *Runs) *BillingStore {
	return &BillingStore{
		policy: billing.PolicyOrganization, keys: map[uuid.UUID]billing.Key{}, sealed: map[uuid.UUID][]byte{},
		persons: map[uuid.UUID]billing.PersonLimit{}, runs: runs,
	}
}

func (s *BillingStore) lock() func() { s.mu.Lock(); return s.mu.Unlock }

// Policy implements billing.Store.
func (s *BillingStore) Policy(context.Context) (billing.Policy, error) {
	defer s.lock()()
	return s.policy, nil
}

// SetPolicy implements billing.Store.
func (s *BillingStore) SetPolicy(_ context.Context, p billing.Policy, _ uuid.UUID, _ time.Time, ev assistant.Event) error {
	s.told(ev)
	defer s.lock()()
	s.policy = p
	return nil
}

// InsertKey implements billing.Store.
func (s *BillingStore) InsertKey(_ context.Context, k billing.Key, sealed []byte, ev assistant.Event) error {
	defer s.lock()()
	for _, other := range s.keys {
		if other.Scope == k.Scope && other.OwnerID == k.OwnerID && other.Provider == k.Provider {
			return assistant.ErrConflict
		}
	}
	s.keys[k.ID], s.sealed[k.ID] = k, sealed
	s.events = append(s.events, ev)
	return nil
}

// Key implements billing.Store.
func (s *BillingStore) Key(_ context.Context, id uuid.UUID) (billing.Key, error) {
	defer s.lock()()
	k, ok := s.keys[id]
	if !ok {
		return billing.Key{}, assistant.ErrNotFound
	}
	return k, nil
}

// Keys implements billing.Store.
func (s *BillingStore) Keys(_ context.Context, scope runs.KeyScope, owners []uuid.UUID) ([]billing.Key, error) {
	defer s.lock()()
	var out []billing.Key
	for _, k := range s.keys {
		if k.Scope == scope && (owners == nil || slices.Contains(owners, k.OwnerID)) {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b billing.Key) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// Sealed implements billing.Store.
func (s *BillingStore) Sealed(_ context.Context, id uuid.UUID) ([]byte, error) {
	defer s.lock()()
	sealed, ok := s.sealed[id]
	if !ok {
		return nil, assistant.ErrNotFound
	}
	return sealed, nil
}

// SealedOf returns what is stored for a key, for tests that check it is
// not the key.
func (s *BillingStore) SealedOf(id uuid.UUID) []byte {
	defer s.lock()()
	return s.sealed[id]
}

// ReplaceSecret implements billing.Store.
func (s *BillingStore) ReplaceSecret(_ context.Context, id uuid.UUID, sealed []byte, last4 string, at time.Time, ev assistant.Event) error {
	defer s.lock()()
	k, ok := s.keys[id]
	if !ok {
		return assistant.ErrNotFound
	}
	k.Last4, k.UpdatedAt = last4, at
	s.keys[id], s.sealed[id] = k, sealed
	s.events = append(s.events, ev)
	return nil
}

// SetLimits implements billing.Store.
func (s *BillingStore) SetLimits(_ context.Context, id uuid.UUID, monthly, person *billing.Micros, at time.Time, ev assistant.Event) error {
	defer s.lock()()
	k, ok := s.keys[id]
	if !ok {
		return assistant.ErrNotFound
	}
	k.MonthlyLimit, k.PersonLimit, k.UpdatedAt = monthly, person, at
	s.keys[id] = k
	s.events = append(s.events, ev)
	return nil
}

// DeleteKey implements billing.Store.
func (s *BillingStore) DeleteKey(_ context.Context, id uuid.UUID, ev assistant.Event) error {
	defer s.lock()()
	if _, ok := s.keys[id]; !ok {
		return assistant.ErrNotFound
	}
	delete(s.keys, id)
	delete(s.sealed, id)
	s.events = append(s.events, ev)
	return nil
}

// PersonLimits implements billing.Store.
func (s *BillingStore) PersonLimits(context.Context) ([]billing.PersonLimit, error) {
	defer s.lock()()
	var out []billing.PersonLimit
	for _, l := range s.persons {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b billing.PersonLimit) int { return strings.Compare(a.UserID.String(), b.UserID.String()) })
	return out, nil
}

// PersonLimit implements billing.Store.
func (s *BillingStore) PersonLimit(_ context.Context, id uuid.UUID) (*billing.Micros, error) {
	defer s.lock()()
	if l, ok := s.persons[id]; ok {
		return new(l.MonthlyLimit), nil
	}
	return nil, nil
}

// SetPersonLimit implements billing.Store.
func (s *BillingStore) SetPersonLimit(_ context.Context, l billing.PersonLimit, ev assistant.Event) error {
	s.told(ev)
	defer s.lock()()
	s.persons[l.UserID] = l
	return nil
}

// DeletePersonLimit implements billing.Store.
func (s *BillingStore) DeletePersonLimit(_ context.Context, id uuid.UUID, ev assistant.Event) error {
	s.told(ev)
	defer s.lock()()
	if _, ok := s.persons[id]; !ok {
		return assistant.ErrNotFound
	}
	delete(s.persons, id)
	return nil
}

// Spent implements billing.Store.
func (s *BillingStore) Spent(_ context.Context, keyID uuid.UUID, person *uuid.UUID, from, to time.Time) (billing.Micros, error) {
	var sum billing.Micros
	for _, r := range s.runs.all() {
		if paidWith(r, keyID) && inSpan(r, from, to) && (person == nil || r.RequestedBy == *person) {
			sum += usd(r.Usage.CostUSD)
		}
	}
	return sum, nil
}

// Usage implements billing.Store.
func (s *BillingStore) Usage(_ context.Context, q billing.UsageQuery) ([]billing.UsageRow, error) {
	rows := map[[2]string]*billing.UsageRow{}
	for _, r := range s.runs.all() {
		if !inSpan(r, q.From, q.To) || (q.PersonID != nil && r.RequestedBy != *q.PersonID) {
			continue
		}
		group := [2]string{r.RequestedBy.String()}
		switch q.By {
		case billing.ByChannel:
			group = [2]string{channelGroup(r)}
		case billing.ByModel:
			group = [2]string{r.Usage.Model, r.Provider}
		}
		row := rows[group]
		if row == nil {
			row = &billing.UsageRow{Group: group[0], Provider: group[1]}
			rows[group] = row
		}
		row.Runs++
		row.InputTokens += int64(r.Usage.InputTokens)
		row.OutputTokens += int64(r.Usage.OutputTokens)
		row.Cost += usd(r.Usage.CostUSD)
	}
	out := make([]billing.UsageRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, *row)
	}
	slices.SortFunc(out, func(a, b billing.UsageRow) int {
		return cmp.Or(cmp.Compare(b.Cost, a.Cost), strings.Compare(a.Group, b.Group))
	})
	return out, nil
}

// channelGroup is the row a run counts in by channel: its channel, and
// for the runs without one the searches' or the evaluations', as the
// store groups them.
func channelGroup(r runs.Run) string {
	switch {
	case r.ChannelID != uuid.Nil():
		return r.ChannelID.String()
	case r.Trigger == runs.TriggerSearch:
		return "searches"
	}
	return "evaluations"
}

func inSpan(r runs.Run, from, to time.Time) bool {
	return !r.StartedAt.Before(from) && r.StartedAt.Before(to)
}

// paidWith reports whether keyID paid for r. The nil key is the configured
// fallback: it paid only the runs on the organization's scope, not those no
// key paid.
func paidWith(r runs.Run, keyID uuid.UUID) bool {
	return r.KeyID == keyID && (keyID != uuid.Nil() || r.KeyScope == runs.ScopeOrganization)
}

func usd(cost float64) billing.Micros { return billing.Micros(math.Round(cost * 1e6)) }

// Spend is an in-memory billing.Spend that keeps every spend it loaded.
type Spend struct {
	mu   sync.Mutex
	kept map[string]billing.Micros
	// Fail makes Add fail, as a Redis that is gone does; Unreadable makes
	// Spent fail, as a Redis and a database that are both gone do.
	Fail, Unreadable bool
}

// NewSpend returns nothing kept.
func NewSpend() *Spend { return &Spend{kept: map[string]billing.Micros{}} }

// Spent implements billing.Spend.
func (s *Spend) Spent(ctx context.Context, account string, load func(context.Context) (billing.Micros, error)) (billing.Micros, error) {
	s.mu.Lock()
	if s.Unreadable {
		s.mu.Unlock()
		return 0, errors.New("assistanttest: spend is gone")
	}
	if m, ok := s.kept[account]; ok {
		s.mu.Unlock()
		return m, nil
	}
	s.mu.Unlock()
	m, err := load(ctx)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kept[account] = m
	return m, nil
}

// Add implements billing.Spend.
func (s *Spend) Add(_ context.Context, account string, cost billing.Micros) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Fail {
		return errors.New("assistanttest: spend is gone")
	}
	if m, ok := s.kept[account]; ok {
		s.kept[account] = m + cost
	}
	return nil
}

// Sealer is the connectors module's sealer fake, which billing's keys use
// too: a sealed key is not the key and opens only with its binding.
type Sealer = connectorstest.Sealer

// Fallback is a configured anthropic key, for NewBilling.
var Fallback = &billing.Fallback{Provider: "anthropic", Secret: "configured-test-key"}

// NewBilling returns billing on the in-memory store, spend and sealer,
// for TestModels, with fallback as the configured key (nil for none), and
// channels answering who manages a channel; now is its clock, time.Now
// when nil.
func NewBilling(runs *Runs, channels billing.Channels, now func() time.Time, fallback *billing.Fallback) (*billing.Service, *BillingStore) {
	store := NewBillingStore(runs)
	return billing.NewService(billing.Ports{
		Store: store, Spend: NewSpend(), Sealer: Sealer{}, Channels: channels, Models: TestModels, Fallback: fallback, Now: now,
	}), store
}

// SearchModel implements billing.Store.
func (s *BillingStore) SearchModel(context.Context) (embeddings.SearchModel, error) {
	defer s.lock()()
	return s.search, nil
}

// SetSearchModel implements billing.Store.
func (s *BillingStore) SetSearchModel(_ context.Context, m embeddings.SearchModel, _ uuid.UUID, _ time.Time, ev assistant.Event) error {
	s.told(ev)
	defer s.lock()()
	s.search = m
	return nil
}

// told keeps a change's event, as the store writes it with the change.
func (s *BillingStore) told(ev assistant.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, ev)
}

// BusiestRequesters implements billing.Store.
func (s *BillingStore) BusiestRequesters(_ context.Context, since time.Time, n int) ([]billing.Requested, error) {
	counts := map[uuid.UUID]int{}
	for _, r := range s.runs.all() {
		if !r.StartedAt.Before(since) && !slices.Contains([]runs.Trigger{runs.TriggerEvaluation, runs.TriggerEmbed, runs.TriggerSearch}, r.Trigger) {
			counts[r.RequestedBy]++
		}
	}
	out := make([]billing.Requested, 0, len(counts))
	for id, c := range counts {
		out = append(out, billing.Requested{PersonID: id, Runs: c})
	}
	slices.SortFunc(out, func(a, b billing.Requested) int { return cmp.Or(b.Runs-a.Runs, a.PersonID.Compare(b.PersonID)) })
	return out[:min(n, len(out))], nil
}
