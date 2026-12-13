// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
)

func toHost(r gen.IdentityInternalHost) hosts.Host {
	return hosts.Host{Name: r.Host, Port: int(r.Port), CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}
}

// port is a checked port (1 to 65535) as the column's type.
func port(p int) int32 { return safecast.IntToInt32(min(max(p, 0), 65535)) }

// InsertHost implements hosts.Store.
func (s *Store) InsertHost(ctx context.Context, h hosts.Host) error {
	return s.q(ctx).InsertInternalHost(ctx, gen.InsertInternalHostParams{Host: h.Name, Port: port(h.Port), CreatedBy: h.CreatedBy, CreatedAt: h.CreatedAt})
}

// Host implements hosts.Store.
func (s *Store) Host(ctx context.Context, name string, p int) (hosts.Host, error) {
	r, err := s.q(ctx).InternalHost(ctx, gen.InternalHostParams{Host: name, Port: port(p)})
	if err != nil {
		return hosts.Host{}, notFound(err)
	}
	return toHost(r), nil
}

// Hosts implements hosts.Store.
func (s *Store) Hosts(ctx context.Context) ([]hosts.Host, error) {
	rows, err := s.q(ctx).InternalHosts(ctx)
	return mapAll(rows, toHost), err
}

// DeleteHost implements hosts.Store.
func (s *Store) DeleteHost(ctx context.Context, name string, p int) error {
	rows, err := s.q(ctx).DeleteInternalHost(ctx, gen.DeleteInternalHostParams{Host: name, Port: port(p)})
	return one(rows, err, identity.ErrNotFound)
}
