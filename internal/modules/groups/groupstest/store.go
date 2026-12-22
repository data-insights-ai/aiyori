// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package groupstest has in-memory fakes of the groups module's ports, for
// its tests and those of the packages that use it.
package groupstest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
)

// errHandleTaken is the store's ErrConflict for a taken handle.
var errHandleTaken = fmt.Errorf("%w: handle: another group has it", identity.ErrConflict)

// errExternalTaken is the adapter's answer to a provider's id of another
// group.
var errExternalTaken = fmt.Errorf("%w: externalId: another group of the provider has it", identity.ErrConflict)

// errDuplicate and errNoGroup are the fake's answers to what the table's
// primary key and the members' foreign key refuse.
var (
	errDuplicate = errors.New("groupstest: a group of this id is stored already")
	errNoGroup   = errors.New("groupstest: a member of no group")
)

// membership is one person in one group.
type membership struct{ group, user uuid.UUID }

type data struct {
	groups  map[uuid.UUID]groups.Group
	members map[membership]time.Time
	events  []uuid.UUID
	// memberEvents are the members' events, in order.
	memberEvents []MemberEvent
}

func (d data) clone() data {
	return data{groups: maps.Clone(d.groups), members: maps.Clone(d.members), events: slices.Clone(d.events), memberEvents: slices.Clone(d.memberEvents)}
}

// Store implements groups.Store in memory (moduletest.Memory): a failed
// transaction changes nothing, and events count only when theirs commits.
type Store struct{ m *moduletest.Memory[data] }

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{m: moduletest.NewMemory(data{groups: map[uuid.UUID]groups.Group{}, members: map[membership]time.Time{}}, data.clone)}
}

var _ groups.Store = (*Store)(nil)

func (s *Store) lock() func() { return s.m.Lock() }

func (s *Store) data() *data { return s.m.Data() }

// InTx implements groups.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, groups.Store) error) error {
	if tx, ok := ctx.Value(txKey{}).(*Store); ok {
		return fn(ctx, tx) // joins the transaction it runs in, as the schema's does
	}
	return s.m.Tx(func(m *moduletest.Memory[data]) error {
		tx := &Store{m: m}
		return fn(context.WithValue(ctx, txKey{}, tx), tx)
	})
}

// txKey holds the transaction a context runs in.
type txKey struct{}

// Emit implements groups.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, groupID uuid.UUID) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().events = append(s.data().events, groupID)
	return nil
}

// Events are the groups whose EventUpdated was written, in order.
func (s *Store) Events() []uuid.UUID {
	defer s.lock()()
	return slices.Clone(s.data().events)
}

// Insert implements groups.Store: a new group is managed by no claim.
func (s *Store) Insert(_ context.Context, g groups.Group) error {
	defer s.lock()()
	if _, ok := s.data().groups[g.ID]; ok {
		return errDuplicate
	}
	if err := s.taken(g); err != nil {
		return err
	}
	g.Members, g.ManagedByName, g.ClaimProvider, g.Claim = nil, "", nil, ""
	s.data().groups[g.ID] = g
	return nil
}

// taken is the conflict of g's handle or its provider's id with another
// group's, as the table's unique keys answer.
func (s *Store) taken(g groups.Group) error {
	managedBy := g.ManagedBy
	if old, ok := s.data().groups[g.ID]; ok {
		managedBy = old.ManagedBy
	}
	for _, other := range s.data().groups {
		switch {
		case other.ID == g.ID:
		case other.Handle == g.Handle:
			return errHandleTaken
		case managedBy != nil && other.ManagedBy != nil && *other.ManagedBy == *managedBy && g.ExternalID != "" && other.ExternalID == g.ExternalID:
			return errExternalTaken
		}
	}
	return nil
}

// ByID implements groups.Store.
func (s *Store) ByID(_ context.Context, id uuid.UUID) (groups.Group, error) {
	defer s.lock()()
	g, ok := s.data().groups[id]
	if !ok {
		return groups.Group{}, identity.ErrNotFound
	}
	return g, nil
}

// ByIDs implements groups.Store.
func (s *Store) ByIDs(_ context.Context, ids []uuid.UUID) ([]groups.Group, error) {
	defer s.lock()()
	var out []groups.Group
	for _, g := range s.data().groups {
		if slices.Contains(ids, g.ID) {
			out = append(out, g)
		}
	}
	return slices.SortedFunc(slices.Values(out), byHandle), nil
}

// ForUpdate implements groups.Store; the fake's lock is its mutex.
func (s *Store) ForUpdate(ctx context.Context, id uuid.UUID) (groups.Group, error) {
	return s.ByID(ctx, id)
}

// All implements groups.Store.
func (s *Store) All(context.Context) ([]groups.Group, error) {
	defer s.lock()()
	return slices.SortedFunc(maps.Values(s.data().groups), byHandle), nil
}

func byHandle(a, b groups.Group) int { return strings.Compare(a.Handle, b.Handle) }

// Update implements groups.Store: the handle, name, provider's id and
// time change; a group that is not there stays so.
func (s *Store) Update(_ context.Context, g groups.Group) error {
	defer s.lock()()
	old, ok := s.data().groups[g.ID]
	if !ok {
		return nil
	}
	if err := s.taken(g); err != nil {
		return err
	}
	old.Handle, old.DisplayName, old.ExternalID, old.UpdatedAt = g.Handle, g.DisplayName, g.ExternalID, g.UpdatedAt
	s.data().groups[g.ID] = old
	return nil
}

// Delete implements groups.Store.
func (s *Store) Delete(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data().groups, id)
	maps.DeleteFunc(s.data().members, func(m membership, _ time.Time) bool { return m.group == id })
	return nil
}

// AddMember implements groups.Store: of a group that exists.
func (s *Store) AddMember(_ context.Context, groupID, userID uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	if _, ok := s.data().groups[groupID]; !ok {
		return false, errNoGroup
	}
	m := membership{groupID, userID}
	if _, ok := s.data().members[m]; ok {
		return false, nil
	}
	s.data().members[m] = at
	return true, nil
}

// RemoveMember implements groups.Store.
func (s *Store) RemoveMember(_ context.Context, groupID, userID uuid.UUID) (bool, error) {
	defer s.lock()()
	m := membership{groupID, userID}
	_, ok := s.data().members[m]
	delete(s.data().members, m)
	return ok, nil
}

// CountMembers implements groups.Store.
func (s *Store) CountMembers(_ context.Context, groupID uuid.UUID) (int, error) {
	defer s.lock()()
	n := 0
	for m := range s.data().members {
		if m.group == groupID {
			n++
		}
	}
	return n, nil
}

// Members implements groups.Store.
func (s *Store) Members(_ context.Context, groupIDs []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	defer s.lock()()
	type added struct {
		user uuid.UUID
		at   time.Time
	}
	byGroup := map[uuid.UUID][]added{}
	for m, at := range s.data().members {
		if slices.Contains(groupIDs, m.group) {
			byGroup[m.group] = append(byGroup[m.group], added{m.user, at})
		}
	}
	out := map[uuid.UUID][]uuid.UUID{}
	for _, id := range groupIDs {
		if _, ok := s.data().groups[id]; ok {
			out[id] = []uuid.UUID{}
		}
	}
	for g, list := range byGroup {
		slices.SortFunc(list, func(a, b added) int {
			return cmp.Or(a.at.Compare(b.at), strings.Compare(a.user.String(), b.user.String()))
		})
		for _, a := range list {
			out[g] = append(out[g], a.user)
		}
	}
	return out, nil
}

// EraseMember implements groups.Store.
func (s *Store) EraseMember(_ context.Context, userID uuid.UUID, created bool) error {
	defer s.lock()()
	if created {
		maps.DeleteFunc(s.data().groups, func(_ uuid.UUID, g groups.Group) bool { return g.CreatedBy == userID })
	}
	maps.DeleteFunc(s.data().members, func(m membership, _ time.Time) bool {
		_, kept := s.data().groups[m.group]
		return m.user == userID || !kept
	})
	return nil
}

// People is the accounts that are enabled people; every other id is
// disabled, unknown or no person.
type People struct {
	mu    sync.Mutex
	on    map[uuid.UUID]bool
	asked []uuid.UUID
}

// Asked are the ids InsidersOf was asked about, in order, repeats kept.
func (p *People) Asked() []uuid.UUID {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

// Enable makes ids enabled people; Disable takes them out again.
func (p *People) Enable(ids ...uuid.UUID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.on == nil {
		p.on = map[uuid.UUID]bool{}
	}
	for _, id := range ids {
		p.on[id] = true
	}
}

// Disable takes ids out of the enabled people.
func (p *People) Disable(ids ...uuid.UUID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, id := range ids {
		delete(p.on, id)
	}
}

// InsidersOf implements groups.People.
func (p *People) InsidersOf(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, ids...)
	var out []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if p.on[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// Managed implements groups.Store, by creation.
func (s *Store) Managed(_ context.Context, providerID uuid.UUID, q groups.ManagedQuery) ([]groups.Group, int, error) {
	defer s.lock()()
	var all []groups.Group
	for _, g := range s.data().groups {
		if g.ManagedBy != nil && *g.ManagedBy == providerID && (q.DisplayName == "" || g.DisplayName == q.DisplayName) &&
			(q.ExternalID == "" || g.ExternalID == q.ExternalID) {
			all = append(all, g)
		}
	}
	slices.SortFunc(all, func(a, b groups.Group) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID)) })
	from := min(q.Offset, len(all))
	return all[from:min(from+q.Limit, len(all))], len(all), nil
}
