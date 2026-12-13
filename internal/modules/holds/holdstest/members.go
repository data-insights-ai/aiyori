// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holdstest

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
)

// MemberStore implements members.Store in memory.
type MemberStore struct {
	mu      sync.Mutex
	changes map[string]members.Change
}

var _ members.Store = (*MemberStore)(nil)

// SaveChanges implements members.Store.
func (m *MemberStore) SaveChanges(_ context.Context, changes []members.Change) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.changes == nil {
		m.changes = map[string]members.Change{}
	}
	for _, c := range changes {
		if _, ok := m.changes[c.ID]; !ok {
			m.changes[c.ID] = c
		}
	}
	return nil
}

// Changes implements members.Store: oldest first, at the same time by
// audit id, as the query orders them.
func (m *MemberStore) Changes(_ context.Context, channelID uuid.UUID) ([]members.Change, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []members.Change
	for _, c := range m.changes {
		if c.ChannelID == channelID {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b members.Change) int { return cmp.Or(a.At.Compare(b.At), strings.Compare(a.ID, b.ID)) })
	return out, nil
}

// DropExcept implements members.Store.
func (m *MemberStore) DropExcept(_ context.Context, keep []uuid.UUID) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, c := range m.changes {
		if !slices.Contains(keep, c.ChannelID) {
			delete(m.changes, id)
			n++
		}
	}
	return n, nil
}
