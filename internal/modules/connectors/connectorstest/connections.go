// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// SaveConnection implements connectors.Store: a new connection is
// version 1, a saved one counts its version up; neither is refreshed yet,
// and Granted is read from Scopes, never stored.
func (s *Connectors) SaveConnection(_ context.Context, c connectors.Connection, ev connectors.Event) (uuid.UUID, error) {
	id := c.ID
	c.Version, c.RefreshedAt, c.Granted = 1, nil, nil
	err := s.write(ev, func() error {
		if _, ok := s.servers[c.ServerID]; !ok {
			return errNoServer
		}
		if s.appGone(c) {
			return connectors.ErrAppGone
		}
		for _, other := range s.connections {
			if other.ServerID == c.ServerID && other.Side == c.Side && other.OwnerID == c.OwnerID && other.Account == c.Account {
				id, c.ID, c.Version = other.ID, other.ID, other.Version+1
			}
		}
		s.connections[id] = c
		return nil
	})
	return id, err
}

// DeleteConnection implements connectors.Store.
func (s *Connectors) DeleteConnection(_ context.Context, id uuid.UUID, ev connectors.Event) error {
	return s.write(ev, func() error {
		if _, ok := s.connections[id]; !ok {
			return connectors.ErrNotFound
		}
		delete(s.connections, id)
		return nil
	})
}

// SetConnectionAccesses implements connectors.Store.
func (s *Connectors) SetConnectionAccesses(_ context.Context, id uuid.UUID, accesses []string, ev connectors.Event) error {
	return s.write(ev, func() error {
		c, ok := s.connections[id]
		if !ok {
			return connectors.ErrNotFound
		}
		c.Accesses = slices.Clone(accesses)
		s.connections[id] = c
		return nil
	})
}

// Connection implements connectors.Store.
func (s *Connectors) Connection(_ context.Context, id uuid.UUID) (connectors.Connection, error) {
	return get(&s.mu, s.connections, id)
}

// ConnectionOf implements connectors.Store.
func (s *Connectors) ConnectionOf(_ context.Context, serverID uuid.UUID, side connectors.Side, owner uuid.UUID, account string) (connectors.Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.connections {
		if c.ServerID == serverID && c.Side == side && c.OwnerID == owner && c.Account == account {
			return c, nil
		}
	}
	return connectors.Connection{}, connectors.ErrNotFound
}

// Connections implements connectors.Store.
func (s *Connectors) Connections(_ context.Context, side connectors.Side, owners []uuid.UUID) ([]connectors.Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []connectors.Connection
	for _, c := range s.connections {
		if c.Side == side && (owners == nil || slices.Contains(owners, c.OwnerID)) {
			out = append(out, c)
		}
	}
	return byConnectedAt(out), nil
}

// RefreshConnection implements connectors.Store: one renewal of a
// connection at a time, as the row lock does; of what renew returns, only
// the tokens and their expiry are stored.
func (s *Connectors) RefreshConnection(
	_ context.Context, id uuid.UUID, at time.Time, renew func(connectors.Connection) (*connectors.Connection, error),
) (connectors.Connection, error) {
	lock := s.lockOf(id)
	lock.Lock()
	defer lock.Unlock()
	stored, err := get(&s.mu, s.connections, id)
	if err != nil {
		return stored, err
	}
	next, err := renew(stored)
	if err != nil || next == nil {
		return stored, err
	}
	stored.Sealed, stored.ExpiresAt, stored.Version, stored.RefreshedAt = next.Sealed, next.ExpiresAt, stored.Version+1, &at
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connections[id] = stored
	return stored, nil
}

func (s *Connectors) lockOf(id uuid.UUID) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks == nil {
		s.locks = map[uuid.UUID]*sync.Mutex{}
	}
	if s.locks[id] == nil {
		s.locks[id] = &sync.Mutex{}
	}
	return s.locks[id]
}

// ServerConnections implements connectors.Store.
func (s *Connectors) ServerConnections(_ context.Context, serverID uuid.UUID) ([]connectors.Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []connectors.Connection
	for _, c := range s.connections {
		if c.ServerID == serverID {
			out = append(out, c)
		}
	}
	return byConnectedAt(out), nil
}

// GrantHeld implements connectors.Store.
func (s *Connectors) GrantHeld(_ context.Context, c connectors.Connection) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.Subject == "" {
		return false, nil
	}
	for _, o := range s.connections {
		if o.ID != c.ID && o.Subject == c.Subject && o.Issuer == c.Issuer && o.ClientID == c.ClientID {
			return true, nil
		}
	}
	return false, nil
}

// byConnectedAt orders connections as the queries do: by when they were
// made, then by id.
func byConnectedAt(list []connectors.Connection) []connectors.Connection {
	slices.SortFunc(list, func(a, b connectors.Connection) int {
		return cmp.Or(a.ConnectedAt.Compare(b.ConnectedAt), strings.Compare(a.ID.String(), b.ID.String()))
	})
	return list
}

// UnboundSeals implements connectors.Store.
func (s *Connectors) UnboundSeals(context.Context) ([]connectors.Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []connectors.Connection
	for id, c := range s.Unbound {
		c.ID = id
		out = append(out, c)
	}
	return out, nil
}

// DropUnboundSeal implements connectors.Store.
func (s *Connectors) DropUnboundSeal(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Unbound, id)
	return nil
}
