// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package connectorstest holds in-memory fakes of the connectors module's
// ports for tests: its store, an MCP server with its authorization
// server, a sealer, and the assistant module's scopes and skills.
package connectorstest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// Connectors is an in-memory connectors.Store; it keeps the events of
// the writes that succeeded and the connectors they removed.
type Connectors struct {
	mu          sync.Mutex
	locks       map[uuid.UUID]*sync.Mutex
	servers     map[uuid.UUID]connectors.Server
	connectors  map[uuid.UUID]connectors.Connector
	connections map[uuid.UUID]connectors.Connection
	apps        map[uuid.UUID]connectors.OwnApp
	installed   map[uuid.UUID]connectors.InstallationApp
	events      []connectors.Event
	removed     []uuid.UUID
	calls       map[uuid.UUID]connectors.Call
	settled     []uuid.UUID
	// Unbound are the connections a migration listed in unbound_seals.
	Unbound map[uuid.UUID]connectors.Connection
}

// NewConnectors returns an empty store.
func NewConnectors() *Connectors {
	return &Connectors{
		servers: map[uuid.UUID]connectors.Server{}, connectors: map[uuid.UUID]connectors.Connector{},
		connections: map[uuid.UUID]connectors.Connection{}, apps: map[uuid.UUID]connectors.OwnApp{},
		installed: map[uuid.UUID]connectors.InstallationApp{}, calls: map[uuid.UUID]connectors.Call{},
	}
}

// Events are the events of the writes so far, oldest first.
func (s *Connectors) Events() []connectors.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

// Removed are the connectors removed so far, each of which the postgres
// store tells with connectors.Removed.
func (s *Connectors) Removed() []uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.removed)
}

func (s *Connectors) write(ev connectors.Event, fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(); err != nil {
		return err
	}
	s.events = append(s.events, ev)
	return nil
}

// InsertServer implements connectors.Store: a new server is enabled and
// takes own apps, as the columns default; an admin changes either after.
func (s *Connectors) InsertServer(_ context.Context, srv connectors.Server, ev connectors.Event) error {
	return s.write(ev, func() error {
		for _, other := range s.servers {
			if other.Name == srv.Name {
				return fmt.Errorf("%w: name", connectors.ErrConflict)
			}
		}
		srv.Enabled, srv.OwnApps = true, true
		s.servers[srv.ID] = srv
		return nil
	})
}

// PutBuiltinServer implements connectors.Store.
func (s *Connectors) PutBuiltinServer(_ context.Context, srv connectors.Server) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, other := range s.servers {
		if other.Name == srv.Name && other.ID != srv.ID {
			return fmt.Errorf("%w: name", connectors.ErrConflict)
		}
	}
	kept, ok := s.servers[srv.ID]
	if !ok {
		srv.Kind, srv.Auth, srv.Enabled, srv.OwnApps = connectors.KindBuiltin, connectors.AuthOAuth, true, true
		s.servers[srv.ID] = srv
		return nil
	}
	kept.Name, kept.Title, kept.Description, kept.Accesses = srv.Name, srv.Title, srv.Description, srv.Accesses
	s.servers[srv.ID] = kept
	return nil
}

// SetChannelsUseOrganization implements connectors.Store.
func (s *Connectors) SetChannelsUseOrganization(_ context.Context, id uuid.UUID, allowed bool, ev connectors.Event) error {
	return s.write(ev, func() error {
		srv, ok := s.servers[id]
		if !ok {
			return connectors.ErrNotFound
		}
		srv.ChannelsUseOrganization = allowed
		s.servers[id] = srv
		return nil
	})
}

// SetServerEnabled implements connectors.Store.
func (s *Connectors) SetServerEnabled(_ context.Context, id uuid.UUID, enabled bool, ev connectors.Event) error {
	return s.write(ev, func() error {
		srv, ok := s.servers[id]
		if !ok {
			return connectors.ErrNotFound
		}
		srv.Enabled = enabled
		s.servers[id] = srv
		return nil
	})
}

// DeleteServer implements connectors.Store: its connectors, connections
// and apps go with it, as the foreign keys cascade.
func (s *Connectors) DeleteServer(_ context.Context, id uuid.UUID, ev connectors.Event) error {
	return s.write(ev, func() error {
		if _, ok := s.servers[id]; !ok {
			return connectors.ErrNotFound
		}
		delete(s.servers, id)
		s.removed = append(s.removed, dropWhere(s.connectors, func(c connectors.Connector) bool { return c.ServerID == id })...)
		dropWhere(s.connections, func(c connectors.Connection) bool { return c.ServerID == id })
		dropWhere(s.apps, func(a connectors.OwnApp) bool { return a.ServerID == id })
		delete(s.installed, id)
		return nil
	})
}

// dropWhere deletes the values of m that drop says to and returns their
// keys.
func dropWhere[V any](m map[uuid.UUID]V, drop func(V) bool) []uuid.UUID {
	var gone []uuid.UUID
	for k, v := range m {
		if drop(v) {
			delete(m, k)
			gone = append(gone, k)
		}
	}
	slices.SortFunc(gone, uuid.UUID.Compare)
	return gone
}

// Server implements connectors.Store.
func (s *Connectors) Server(_ context.Context, id uuid.UUID) (connectors.Server, error) {
	return get(&s.mu, s.servers, id)
}

func get[V any](mu *sync.Mutex, m map[uuid.UUID]V, id uuid.UUID) (V, error) {
	mu.Lock()
	defer mu.Unlock()
	v, ok := m[id]
	if !ok {
		return v, connectors.ErrNotFound
	}
	return v, nil
}

// Servers implements connectors.Store.
func (s *Connectors) Servers(context.Context) ([]connectors.Server, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Collect(maps.Values(s.servers))
	slices.SortFunc(out, func(a, b connectors.Server) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// errNoServer is the fake's answer to a row of a server that is not in
// the catalog, which the foreign keys refuse.
var errNoServer = errors.New("connectorstest: no such server")

// InsertConnector implements connectors.Store: of a server in the
// catalog, with no import yet, which only SetImport records.
func (s *Connectors) InsertConnector(_ context.Context, c connectors.Connector, ev connectors.Event) error {
	return s.write(ev, func() error {
		if _, ok := s.servers[c.ServerID]; !ok {
			return errNoServer
		}
		for _, other := range s.connectors {
			if other.ServerID == c.ServerID && other.Scope == c.Scope && other.OwnerID == c.OwnerID {
				return fmt.Errorf("%w: serverId", connectors.ErrConflict)
			}
		}
		c.Import = connectors.Import{}
		s.connectors[c.ID] = c
		return nil
	})
}

// DeleteConnector implements connectors.Store.
func (s *Connectors) DeleteConnector(_ context.Context, id uuid.UUID, ev connectors.Event) error {
	return s.write(ev, func() error {
		if _, ok := s.connectors[id]; !ok {
			return connectors.ErrNotFound
		}
		delete(s.connectors, id)
		s.removed = append(s.removed, id)
		return nil
	})
}

// TellRemoved implements connectors.Store.
func (s *Connectors) TellRemoved(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removed = append(s.removed, id)
	return nil
}

// Connector implements connectors.Store.
func (s *Connectors) Connector(_ context.Context, id uuid.UUID) (connectors.Connector, error) {
	return get(&s.mu, s.connectors, id)
}

// Connectors implements connectors.Store.
func (s *Connectors) Connectors(_ context.Context, scope connectors.Scope, owners []uuid.UUID) ([]connectors.Connector, error) {
	return s.connectorsWhere(func(c connectors.Connector) bool {
		return c.Scope == scope && (owners == nil || slices.Contains(owners, c.OwnerID))
	}), nil
}

// RunConnectors implements connectors.Store.
func (s *Connectors) RunConnectors(_ context.Context, sc connectors.Run) ([]connectors.Connector, error) {
	of := map[connectors.Scope]uuid.UUID{connectors.ScopeChannel: sc.ChannelID, connectors.ScopePerson: sc.PersonID, connectors.ScopeAssistant: sc.AssistantID}
	return s.connectorsWhere(func(c connectors.Connector) bool {
		owner, scoped := of[c.Scope]
		return !scoped || owner != uuid.Nil() && owner == c.OwnerID
	}), nil
}

func (s *Connectors) connectorsWhere(keep func(connectors.Connector) bool) []connectors.Connector {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []connectors.Connector
	for _, c := range s.connectors {
		if keep(c) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b connectors.Connector) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID))
	})
	return out
}

// SetImport implements connectors.Store.
func (s *Connectors) SetImport(_ context.Context, id uuid.UUID, i connectors.Import, ev connectors.Event) error {
	return s.write(ev, func() error {
		c, ok := s.connectors[id]
		if !ok {
			return connectors.ErrNotFound
		}
		c.Import = i
		s.connectors[id] = c
		return nil
	})
}

// ErasePerson implements connectors.Store.
func (s *Connectors) ErasePerson(_ context.Context, userID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	personal := dropWhere(s.connectors, func(c connectors.Connector) bool { return c.Scope == connectors.ScopePerson && c.OwnerID == userID })
	s.removed = append(s.removed, personal...)
	dropWhere(s.connections, func(c connectors.Connection) bool { return c.Side == connectors.SidePerson && c.OwnerID == userID })
	dropWhere(s.apps, func(a connectors.OwnApp) bool { return a.OwnerID == userID })
	s.emptyCalls(userID)
	return nil
}

var _ connectors.Store = (*Connectors)(nil)
