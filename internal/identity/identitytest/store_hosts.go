// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
)

// InsertHost implements hosts.Store.
func (s *Store) InsertHost(_ context.Context, h hosts.Host) error {
	defer s.lock()()
	if _, ok := s.data.hosts[h.Entry()]; !ok {
		s.data.hosts[h.Entry()] = h
	}
	return nil
}

// Host implements hosts.Store.
func (s *Store) Host(_ context.Context, name string, port int) (hosts.Host, error) {
	defer s.lock()()
	h, ok := s.data.hosts[hosts.Host{Name: name, Port: port}.Entry()]
	return found(h, ok)
}

// Hosts implements hosts.Store.
func (s *Store) Hosts(context.Context) ([]hosts.Host, error) {
	defer s.lock()()
	return slices.SortedFunc(maps.Values(s.data.hosts), func(a, b hosts.Host) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Port, b.Port))
	}), nil
}

// DeleteHost implements hosts.Store.
func (s *Store) DeleteHost(_ context.Context, name string, port int) error {
	defer s.lock()()
	entry := hosts.Host{Name: name, Port: port}.Entry()
	if _, ok := s.data.hosts[entry]; !ok {
		return identity.ErrNotFound
	}
	delete(s.data.hosts, entry)
	return nil
}
