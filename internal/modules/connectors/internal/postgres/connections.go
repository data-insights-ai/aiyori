// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres/gen"
)

// SaveConnection implements connectors.Store: a connection locks the
// row of the app it signed in with first, as DeleteApp and
// DeleteInstallationApp change it (lockApp).
func (s *Connectors) SaveConnection(ctx context.Context, c connectors.Connection, ev connectors.Event) (uuid.UUID, error) {
	id := c.ID
	err := s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		if err := lockApp(ctx, q, c); err != nil {
			return err
		}
		var err error
		id, err = q.UpsertConnection(ctx, gen.UpsertConnectionParams{
			ID: c.ID, ServerID: c.ServerID, Side: string(c.Side), OwnerID: nullable(c.OwnerID), Issuer: c.Issuer,
			TokenEndpoint: c.TokenEndpoint, RevocationEndpoint: c.RevocationEndpoint, ClientID: c.ClientID, Resource: c.Resource,
			Scopes: c.Scopes, Tokens: c.Sealed, ExpiresAt: c.ExpiresAt, ConnectedBy: c.ConnectedBy, ConnectedAt: c.ConnectedAt,
			Account: c.Account, App: string(c.App), Accesses: nonNil(c.Accesses), Subject: c.Subject,
		})
		return err
	})
	return id, err
}

// lockApp locks the row of the app c signed in with: an own app's, or a
// built-in connector's installation app with c's client; a remote
// server's connection has none. ErrAppGone when it is not there.
func lockApp(ctx context.Context, q *gen.Queries, c connectors.Connection) error {
	var err error
	switch c.App {
	case connectors.AppOwn:
		_, err = q.LockAppOf(ctx, gen.LockAppOfParams{OwnerID: c.OwnerID, ServerID: c.ServerID, ClientID: c.ClientID})
	case connectors.AppOrganization:
		// A server not in the catalog is refused by the connection's
		// foreign key.
		var kind string
		kind, err = q.ServerKind(ctx, c.ServerID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && connectors.Kind(kind) != connectors.KindBuiltin {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = q.LockInstallationAppOf(ctx, gen.LockInstallationAppOfParams{ServerID: c.ServerID, ClientID: c.ClientID})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return connectors.ErrAppGone
	}
	return err
}

// DeleteConnection implements connectors.Store.
func (s *Connectors) DeleteConnection(ctx context.Context, id uuid.UUID, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error { return found(q.DeleteConnection(ctx, id)) })
}

// SetConnectionAccesses implements connectors.Store.
func (s *Connectors) SetConnectionAccesses(ctx context.Context, id uuid.UUID, accesses []string, ev connectors.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return found(q.SetConnectionAccesses(ctx, gen.SetConnectionAccessesParams{ID: id, Accesses: nonNil(accesses)}))
	})
}

// Connection implements connectors.Store.
func (s *Connectors) Connection(ctx context.Context, id uuid.UUID) (connectors.Connection, error) {
	row, err := s.changes.q(ctx).Connection(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return connectors.Connection{}, connectors.ErrNotFound
	}
	return toConnection(row), err
}

// ConnectionOf implements connectors.Store.
func (s *Connectors) ConnectionOf(
	ctx context.Context, serverID uuid.UUID, side connectors.Side, owner uuid.UUID, account string,
) (connectors.Connection, error) {
	row, err := s.changes.q(ctx).ConnectionOf(ctx, gen.ConnectionOfParams{ServerID: serverID, Side: string(side), OwnerID: nullable(owner), Account: account})
	if errors.Is(err, pgx.ErrNoRows) {
		return connectors.Connection{}, connectors.ErrNotFound
	}
	return toConnection(row), err
}

// Connections implements connectors.Store.
func (s *Connectors) Connections(ctx context.Context, side connectors.Side, owners []uuid.UUID) ([]connectors.Connection, error) {
	var rows []gen.ConnectorsConnection
	var err error
	if owners == nil {
		rows, err = s.changes.q(ctx).ConnectionsOfSide(ctx, string(side))
	} else {
		rows, err = s.changes.q(ctx).ConnectionsOfOwners(ctx, gen.ConnectionsOfOwnersParams{Side: string(side), Owners: owners})
	}
	out := make([]connectors.Connection, len(rows))
	for i, r := range rows {
		out[i] = toConnection(r)
	}
	return out, err
}

// RefreshConnection implements connectors.Store: the row stays locked
// (FOR UPDATE) while renew runs, so a second refresh waits and reads what
// the first stored. No screen hears of it: a refresh changes nothing
// anyone sees.
func (s *Connectors) RefreshConnection(
	ctx context.Context, id uuid.UUID, at time.Time, renew func(connectors.Connection) (*connectors.Connection, error),
) (connectors.Connection, error) {
	var out connectors.Connection
	err := s.changes.db.InTx(ctx, func(ctx context.Context) error {
		q := s.changes.q(ctx)
		row, err := q.LockConnection(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return connectors.ErrNotFound
		}
		if err != nil {
			return err
		}
		out = toConnection(row)
		next, err := renew(out)
		if err != nil || next == nil {
			return err
		}
		if err := q.SetConnectionTokens(ctx, gen.SetConnectionTokensParams{
			ID: id, Tokens: next.Sealed, ExpiresAt: next.ExpiresAt, RefreshedAt: &at,
		}); err != nil {
			return err
		}
		out.Sealed, out.ExpiresAt, out.Version, out.RefreshedAt = next.Sealed, next.ExpiresAt, out.Version+1, &at
		return nil
	})
	return out, err
}

// ServerConnections implements connectors.Store.
func (s *Connectors) ServerConnections(ctx context.Context, serverID uuid.UUID) ([]connectors.Connection, error) {
	rows, err := s.changes.q(ctx).ConnectionsOfServer(ctx, serverID)
	out := make([]connectors.Connection, len(rows))
	for i, r := range rows {
		out[i] = toConnection(r)
	}
	return out, err
}

func toConnection(r gen.ConnectorsConnection) connectors.Connection {
	c := connectors.Connection{
		ID: r.ID, ServerID: r.ServerID, Side: connectors.Side(r.Side), Issuer: r.Issuer, TokenEndpoint: r.TokenEndpoint,
		RevocationEndpoint: r.RevocationEndpoint, ClientID: r.ClientID, Resource: r.Resource, Scopes: r.Scopes,
		Sealed: r.Tokens, ExpiresAt: r.ExpiresAt, Version: int(r.Version),
		ConnectedBy: r.ConnectedBy, ConnectedAt: r.ConnectedAt, RefreshedAt: r.RefreshedAt,
		Account: r.Account, App: connectors.App(r.App), Accesses: r.Accesses, Subject: r.Subject,
	}
	if r.OwnerID != nil {
		c.OwnerID = *r.OwnerID
	}
	return c
}

var _ connectors.Store = (*Connectors)(nil)

// GrantHeld implements connectors.Store.
func (s *Connectors) GrantHeld(ctx context.Context, c connectors.Connection) (bool, error) {
	if c.Subject == "" {
		return false, nil
	}
	return s.changes.q(ctx).GrantHeld(ctx, gen.GrantHeldParams{Subject: c.Subject, Issuer: c.Issuer, ClientID: c.ClientID, ID: c.ID})
}

// UnboundSeals implements connectors.Store.
func (s *Connectors) UnboundSeals(ctx context.Context) ([]connectors.Connection, error) {
	rows, err := s.changes.q(ctx).UnboundSeals(ctx)
	out := make([]connectors.Connection, len(rows))
	for i, r := range rows {
		out[i] = connectors.Connection{ID: r.ConnectionID, Issuer: r.Issuer, TokenEndpoint: r.TokenEndpoint,
			RevocationEndpoint: r.RevocationEndpoint, ClientID: r.ClientID, Resource: r.Resource}
	}
	return out, err
}

// DropUnboundSeal implements connectors.Store.
func (s *Connectors) DropUnboundSeal(ctx context.Context, id uuid.UUID) error {
	return s.changes.q(ctx).DeleteUnboundSeal(ctx, id)
}
