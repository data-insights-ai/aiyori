// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres/gen"
)

// SetServerOwnApps implements connectors.Store.
func (s *Connectors) SetServerOwnApps(ctx context.Context, id uuid.UUID, on bool, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return found(q.SetServerOwnApps(ctx, gen.SetServerOwnAppsParams{ID: id, OwnApps: on}))
	})
}

// InsertApp implements connectors.Store.
func (s *Connectors) InsertApp(ctx context.Context, a connectors.OwnApp, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return taken(q.InsertApp(ctx, gen.InsertAppParams{
			ID: a.ID, ServerID: a.ServerID, OwnerID: a.OwnerID, ClientID: a.ClientID, Secret: a.Sealed, CreatedAt: a.CreatedAt,
		}), "the client has an app of yours already")
	})
}

// App implements connectors.Store.
func (s *Connectors) App(ctx context.Context, id uuid.UUID) (connectors.OwnApp, error) {
	return oneApp(s.changes.q(ctx).App(ctx, id))
}

// AppOf implements connectors.Store.
func (s *Connectors) AppOf(ctx context.Context, owner, serverID uuid.UUID, clientID string) (connectors.OwnApp, error) {
	return oneApp(s.changes.q(ctx).AppOf(ctx, gen.AppOfParams{OwnerID: owner, ServerID: serverID, ClientID: clientID}))
}

// Apps implements connectors.Store.
func (s *Connectors) Apps(ctx context.Context, owner uuid.UUID) ([]connectors.OwnApp, error) {
	rows, err := s.changes.q(ctx).AppsOfOwner(ctx, owner)
	out := make([]connectors.OwnApp, len(rows))
	for i, r := range rows {
		out[i] = toApp(r)
	}
	return out, err
}

// SetAppSecret implements connectors.Store.
func (s *Connectors) SetAppSecret(ctx context.Context, id uuid.UUID, sealed []byte, at time.Time, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return found(q.SetAppSecret(ctx, gen.SetAppSecretParams{ID: id, Secret: sealed, UpdatedAt: at}))
	})
}

// DeleteApp implements connectors.Store: it locks the app's row before
// it looks for connections, as SaveConnection does, and an app that is
// there but not deleted is in use.
func (s *Connectors) DeleteApp(ctx context.Context, id uuid.UUID, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		if _, err := q.LockApp(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return connectors.ErrNotFound
		} else if err != nil {
			return err
		}
		n, err := q.DeleteUnusedApp(ctx, id)
		if err != nil || n > 0 {
			return err
		}
		if _, err := oneApp(q.App(ctx, id)); err != nil {
			return err
		}
		return fmt.Errorf("%w: an account is connected with the app; disconnect it first", connectors.ErrConflict)
	})
}

func oneApp(r gen.ConnectorsApp, err error) (connectors.OwnApp, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return connectors.OwnApp{}, connectors.ErrNotFound
	}
	return toApp(r), err
}

func toApp(r gen.ConnectorsApp) connectors.OwnApp {
	return connectors.OwnApp{
		ID: r.ID, ServerID: r.ServerID, OwnerID: r.OwnerID, ClientID: r.ClientID, Sealed: r.Secret, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// InstallationApp implements connectors.Store.
func (s *Connectors) InstallationApp(ctx context.Context, serverID uuid.UUID) (connectors.InstallationApp, error) {
	r, err := s.changes.q(ctx).InstallationApp(ctx, serverID)
	if errors.Is(err, pgx.ErrNoRows) {
		return connectors.InstallationApp{}, connectors.ErrNotFound
	}
	return connectors.InstallationApp{ServerID: r.ServerID, ClientID: r.ClientID, Sealed: r.Secret, UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt}, err
}

// PutInstallationApp implements connectors.Store: the upsert locks the
// app's row before the connections of another client go, as
// DeleteInstallationApp does.
func (s *Connectors) PutInstallationApp(ctx context.Context, a connectors.InstallationApp, ev connectors.Event) ([]connectors.Connection, error) {
	var out []connectors.Connection
	err := s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		err := q.PutInstallationApp(ctx, gen.PutInstallationAppParams{
			ServerID: a.ServerID, ClientID: a.ClientID, Secret: a.Sealed, UpdatedBy: a.UpdatedBy, UpdatedAt: a.UpdatedAt,
		})
		if err != nil {
			return err
		}
		out, err = deleteInstallationConnections(ctx, q, a.ServerID, a.ClientID)
		return err
	})
	return out, err
}

// deleteInstallationConnections deletes the server's connections signed
// in with the installation's app but not with kept, and answers them.
func deleteInstallationConnections(ctx context.Context, q *gen.Queries, serverID uuid.UUID, kept string) ([]connectors.Connection, error) {
	rows, err := q.DeleteInstallationConnections(ctx, gen.DeleteInstallationConnectionsParams{ServerID: serverID, KeptClient: kept})
	out := make([]connectors.Connection, len(rows))
	for i, r := range rows {
		out[i] = toConnection(r)
	}
	return out, err
}

// DeleteInstallationApp implements connectors.Store: it deletes the
// app's row before the connections, so a sign-in's save that holds the
// row (lockApp) is seen, and one that waits for it finds it gone.
func (s *Connectors) DeleteInstallationApp(ctx context.Context, serverID uuid.UUID, ev connectors.Event) ([]connectors.Connection, error) {
	var out []connectors.Connection
	err := s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		if err := found(q.DeleteInstallationApp(ctx, serverID)); err != nil {
			return err
		}
		var err error
		out, err = deleteInstallationConnections(ctx, q, serverID, "")
		return err
	})
	return out, err
}
