// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// SetServerOwnApps implements connectors.Store.
func (s *Connectors) SetServerOwnApps(_ context.Context, id uuid.UUID, on bool, ev connectors.Event) error {
	return s.write(ev, func() error {
		srv, ok := s.servers[id]
		if !ok {
			return connectors.ErrNotFound
		}
		srv.OwnApps = on
		s.servers[id] = srv
		return nil
	})
}

// InsertApp implements connectors.Store: of a server in the catalog.
func (s *Connectors) InsertApp(_ context.Context, a connectors.OwnApp, ev connectors.Event) error {
	return s.write(ev, func() error {
		if _, ok := s.servers[a.ServerID]; !ok {
			return errNoServer
		}
		for _, other := range s.apps {
			if other.OwnerID == a.OwnerID && other.ServerID == a.ServerID && other.ClientID == a.ClientID {
				return fmt.Errorf("%w: client", connectors.ErrConflict)
			}
		}
		a.UpdatedAt = a.CreatedAt
		s.apps[a.ID] = a
		return nil
	})
}

// App implements connectors.Store.
func (s *Connectors) App(_ context.Context, id uuid.UUID) (connectors.OwnApp, error) {
	return get(&s.mu, s.apps, id)
}

// AppOf implements connectors.Store.
func (s *Connectors) AppOf(_ context.Context, owner, serverID uuid.UUID, clientID string) (connectors.OwnApp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.apps {
		if a.OwnerID == owner && a.ServerID == serverID && a.ClientID == clientID {
			return a, nil
		}
	}
	return connectors.OwnApp{}, connectors.ErrNotFound
}

// Apps implements connectors.Store.
func (s *Connectors) Apps(_ context.Context, owner uuid.UUID) ([]connectors.OwnApp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []connectors.OwnApp
	for _, a := range s.apps {
		if a.OwnerID == owner {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b connectors.OwnApp) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID)) })
	return out, nil
}

// SetAppSecret implements connectors.Store.
func (s *Connectors) SetAppSecret(_ context.Context, id uuid.UUID, sealed []byte, at time.Time, ev connectors.Event) error {
	return s.write(ev, func() error {
		a, ok := s.apps[id]
		if !ok {
			return connectors.ErrNotFound
		}
		a.Sealed, a.UpdatedAt = sealed, at
		s.apps[id] = a
		return nil
	})
}

// DeleteApp implements connectors.Store.
func (s *Connectors) DeleteApp(_ context.Context, id uuid.UUID, ev connectors.Event) error {
	return s.write(ev, func() error {
		a, ok := s.apps[id]
		if !ok {
			return connectors.ErrNotFound
		}
		for _, c := range s.connections {
			if c.Side == connectors.SidePerson && c.OwnerID == a.OwnerID && c.ServerID == a.ServerID && c.App == connectors.AppOwn && c.ClientID == a.ClientID {
				return fmt.Errorf("%w: in use", connectors.ErrConflict)
			}
		}
		delete(s.apps, id)
		return nil
	})
}

// InstallationApp implements connectors.Store.
func (s *Connectors) InstallationApp(_ context.Context, serverID uuid.UUID) (connectors.InstallationApp, error) {
	return get(&s.mu, s.installed, serverID)
}

// PutInstallationApp implements connectors.Store: of a server in the
// catalog.
func (s *Connectors) PutInstallationApp(_ context.Context, a connectors.InstallationApp, ev connectors.Event) ([]connectors.Connection, error) {
	var out []connectors.Connection
	err := s.write(ev, func() error {
		if _, ok := s.servers[a.ServerID]; !ok {
			return errNoServer
		}
		s.installed[a.ServerID] = a
		out = s.dropInstallationConnections(a.ServerID, a.ClientID)
		return nil
	})
	return out, err
}

// DeleteInstallationApp implements connectors.Store.
func (s *Connectors) DeleteInstallationApp(_ context.Context, serverID uuid.UUID, ev connectors.Event) ([]connectors.Connection, error) {
	var out []connectors.Connection
	err := s.write(ev, func() error {
		if _, ok := s.installed[serverID]; !ok {
			return connectors.ErrNotFound
		}
		delete(s.installed, serverID)
		out = s.dropInstallationConnections(serverID, "")
		return nil
	})
	return out, err
}

// dropInstallationConnections drops the server's connections signed in
// with the installation's app but not with kept, and answers them.
func (s *Connectors) dropInstallationConnections(serverID uuid.UUID, kept string) []connectors.Connection {
	gone := func(c connectors.Connection) bool {
		return c.ServerID == serverID && c.App == connectors.AppOrganization && c.ClientID != kept
	}
	var out []connectors.Connection
	for _, c := range s.connections {
		if gone(c) {
			out = append(out, c)
		}
	}
	dropWhere(s.connections, gone)
	return out
}

// appGone tells whether the app c signed in with is not there, as the
// postgres store checks it under the app's lock.
func (s *Connectors) appGone(c connectors.Connection) bool {
	switch c.App {
	case connectors.AppOwn:
		return !slices.ContainsFunc(slices.Collect(maps.Values(s.apps)), func(a connectors.OwnApp) bool {
			return a.OwnerID == c.OwnerID && a.ServerID == c.ServerID && a.ClientID == c.ClientID
		})
	case connectors.AppOrganization:
		a, ok := s.installed[c.ServerID]
		return s.servers[c.ServerID].Kind == connectors.KindBuiltin && (!ok || a.ClientID != c.ClientID)
	}
	return false
}
