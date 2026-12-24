// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Connectors implements connectors.Store on the schema connectors.
type Connectors struct {
	changes changes
}

// NewConnectors returns the store on a pool: each write and its events
// are one transaction. With events nil it writes none.
func NewConnectors(db *pgxbackend.Pool, events *outbox.Writer) *Connectors {
	return &Connectors{changes: changes{db: db, events: events}}
}

// InsertServer implements connectors.Store.
func (s *Connectors) InsertServer(ctx context.Context, srv connectors.Server, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return taken(q.InsertConnectorServer(ctx, gen.InsertConnectorServerParams{
			ID: srv.ID, Name: srv.Name, Title: srv.Title, Description: srv.Description, Url: srv.URL, Kind: string(srv.Kind), Auth: string(srv.Auth),
			ClientID: srv.ClientID, Scopes: nonNil(srv.Scopes), ChannelsUseOrganization: srv.ChannelsUseOrganization,
			CreatedBy: srv.CreatedBy, CreatedAt: srv.CreatedAt, Accesses: nonNil(srv.Accesses),
		}), "name: the catalog has a server of this name")
	})
}

// PutBuiltinServer implements connectors.Store.
func (s *Connectors) PutBuiltinServer(ctx context.Context, srv connectors.Server) error {
	return taken(s.changes.q(ctx).PutBuiltinServer(ctx, gen.PutBuiltinServerParams{
		ID: srv.ID, Name: srv.Name, Title: srv.Title, Description: srv.Description, CreatedBy: srv.CreatedBy, CreatedAt: srv.CreatedAt,
		Accesses: nonNil(srv.Accesses),
	}), "name: the catalog has another server of this name")
}

// SetChannelsUseOrganization implements connectors.Store.
func (s *Connectors) SetChannelsUseOrganization(ctx context.Context, id uuid.UUID, allowed bool, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return found(q.SetChannelsUseOrganization(ctx, gen.SetChannelsUseOrganizationParams{ID: id, ChannelsUseOrganization: allowed}))
	})
}

// SetServerEnabled implements connectors.Store.
func (s *Connectors) SetServerEnabled(ctx context.Context, id uuid.UUID, enabled bool, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return found(q.SetServerEnabled(ctx, gen.SetServerEnabledParams{ID: id, Enabled: enabled}))
	})
}

// DeleteServer implements connectors.Store.
func (s *Connectors) DeleteServer(ctx context.Context, id uuid.UUID, ev connectors.Event) error {
	return s.changes.removing(ctx, ev, func(q *gen.Queries) ([]uuid.UUID, error) {
		removed, err := q.ConnectorIDsOfServer(ctx, id)
		if err != nil {
			return nil, err
		}
		return removed, found(q.DeleteConnectorServer(ctx, id))
	})
}

// Server implements connectors.Store.
func (s *Connectors) Server(ctx context.Context, id uuid.UUID) (connectors.Server, error) {
	row, err := s.changes.q(ctx).ConnectorServer(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return connectors.Server{}, connectors.ErrNotFound
	}
	return toServer(row), err
}

// Servers implements connectors.Store.
func (s *Connectors) Servers(ctx context.Context) ([]connectors.Server, error) {
	rows, err := s.changes.q(ctx).ConnectorServers(ctx)
	out := make([]connectors.Server, len(rows))
	for i, r := range rows {
		out[i] = toServer(r)
	}
	return out, err
}

// InsertConnector implements connectors.Store.
func (s *Connectors) InsertConnector(ctx context.Context, c connectors.Connector, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return taken(q.InsertConnector(ctx, gen.InsertConnectorParams{
			ID: c.ID, ServerID: c.ServerID, Scope: string(c.Scope), OwnerID: nullable(c.OwnerID), CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt,
		}), "serverId: the server is bound to this scope already")
	})
}

// DeleteConnector implements connectors.Store.
func (s *Connectors) DeleteConnector(ctx context.Context, id uuid.UUID, ev connectors.Event) error {
	return s.changes.removing(ctx, ev, func(q *gen.Queries) ([]uuid.UUID, error) {
		return []uuid.UUID{id}, found(q.DeleteConnector(ctx, id))
	})
}

// Connector implements connectors.Store.
func (s *Connectors) Connector(ctx context.Context, id uuid.UUID) (connectors.Connector, error) {
	row, err := s.changes.q(ctx).Connector(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return connectors.Connector{}, connectors.ErrNotFound
	}
	return toConnector(row), err
}

// Connectors implements connectors.Store.
func (s *Connectors) Connectors(ctx context.Context, scope connectors.Scope, owners []uuid.UUID) ([]connectors.Connector, error) {
	var rows []gen.ConnectorsConnector
	var err error
	if owners == nil {
		rows, err = s.changes.q(ctx).ConnectorsOfScope(ctx, string(scope))
	} else {
		rows, err = s.changes.q(ctx).ConnectorsOfOwners(ctx, gen.ConnectorsOfOwnersParams{Scope: string(scope), Owners: owners})
	}
	return toConnectors(rows), err
}

// RunConnectors implements connectors.Store.
func (s *Connectors) RunConnectors(ctx context.Context, sc connectors.Run) ([]connectors.Connector, error) {
	rows, err := s.changes.q(ctx).RunConnectors(ctx, gen.RunConnectorsParams{
		ChannelID: nullable(sc.ChannelID), PersonID: nullable(sc.PersonID), AssistantID: nullable(sc.AssistantID),
	})
	return toConnectors(rows), err
}

// TellRemoved implements connectors.Store: Removed alone, in a
// transaction of its own; the work role writes the outbox, so an import
// may tell it.
func (s *Connectors) TellRemoved(ctx context.Context, id uuid.UUID) error {
	return s.changes.removing(ctx, connectors.Event{}, func(*gen.Queries) ([]uuid.UUID, error) { return []uuid.UUID{id}, nil })
}

// SetImport implements connectors.Store.
func (s *Connectors) SetImport(ctx context.Context, id uuid.UUID, i connectors.Import, ev connectors.Event) error {
	state := string(i.State)
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return found(q.SetConnectorImport(ctx, gen.SetConnectorImportParams{
			ID: id, ImportState: &state, ImportCount: safecast.IntToInt32(min(i.Count, 1<<30)), ImportProblem: string(i.Problem), ImportedAt: i.At,
		}))
	})
}

// ErasePerson implements connectors.Store; no screen hears of it, the
// person is gone.
func (s *Connectors) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	return s.changes.db.InTx(ctx, func(ctx context.Context) error {
		err := s.changes.removing(ctx, connectors.Event{}, func(q *gen.Queries) ([]uuid.UUID, error) {
			removed, err := q.PersonConnectorIDs(ctx, &userID)
			if err != nil {
				return nil, err
			}
			if err := q.DeletePersonConnectors(ctx, &userID); err != nil {
				return nil, fmt.Errorf("delete the person's connectors: %w", err)
			}
			if err := q.DeletePersonConnections(ctx, &userID); err != nil {
				return nil, fmt.Errorf("delete the person's connections: %w", err)
			}
			if err := q.DeletePersonApps(ctx, userID); err != nil {
				return nil, fmt.Errorf("delete the person's apps: %w", err)
			}
			return removed, nil
		})
		if err != nil {
			return err
		}
		return s.changes.emptyCalls(ctx, userID)
	})
}

// taken is a clash of a unique key as connectors.ErrConflict.
func taken(err error, what string) error {
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return fmt.Errorf("%w: %s", connectors.ErrConflict, what)
	}
	return err
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func toServer(r gen.ConnectorsServer) connectors.Server {
	return connectors.Server{
		ID: r.ID, Name: r.Name, Title: r.Title, Description: r.Description, URL: r.Url, Kind: connectors.Kind(r.Kind), Auth: connectors.Auth(r.Auth),
		ClientID: r.ClientID, Scopes: r.Scopes, ChannelsUseOrganization: r.ChannelsUseOrganization, Accesses: r.Accesses,
		Enabled: r.Enabled, OwnApps: r.OwnApps, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
	}
}

func toConnectors(rows []gen.ConnectorsConnector) []connectors.Connector {
	out := make([]connectors.Connector, len(rows))
	for i, r := range rows {
		out[i] = toConnector(r)
	}
	return out
}

func toConnector(r gen.ConnectorsConnector) connectors.Connector {
	c := connectors.Connector{
		ID: r.ID, ServerID: r.ServerID, Scope: connectors.Scope(r.Scope), CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
		Import: connectors.Import{Count: int(r.ImportCount), Problem: connectors.Problem(r.ImportProblem), At: r.ImportedAt},
	}
	if r.OwnerID != nil {
		c.OwnerID = *r.OwnerID
	}
	if r.ImportState != nil {
		c.Import.State = connectors.ImportState(*r.ImportState)
	}
	return c
}

// found is a write that changed no row as connectors.ErrNotFound.
func found(rows int64, err error) error {
	if err == nil && rows == 0 {
		return connectors.ErrNotFound
	}
	return err
}

func nullable(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil() {
		return nil
	}
	return &id
}
