// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Filter picks the connectors to list: of a scope, and of one owner, or
// of every owner of the scope for an admin. A person's without an owner
// are the caller's own.
type Filter struct {
	Scope   Scope
	OwnerID *uuid.UUID
}

// List lists the connectors of a scope the caller manages.
func (s *Service) List(ctx context.Context, f Filter) ([]Connector, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var owners []uuid.UUID
	switch {
	case f.Scope == ScopeOrganization:
		err = forbiddenUnless(p.ActsAsAdmin())
	case f.OwnerID != nil:
		err = s.scopes.Manages(ctx, p, f.Scope, *f.OwnerID)
		owners = []uuid.UUID{*f.OwnerID}
	case f.Scope == ScopePerson && !p.ActsAsAdmin():
		owners = []uuid.UUID{p.UserID}
	case f.Scope == ScopeChannel, f.Scope == ScopePerson, f.Scope == ScopeAssistant:
		err = forbiddenUnless(p.ActsAsAdmin())
	default:
		err = invalidField("scope", "organization, channel, person or assistant")
	}
	if err != nil {
		return nil, err
	}
	return s.store.Connectors(ctx, f.Scope, owners)
}

// NewConnector binds a server of the catalog to a scope.
type NewConnector struct {
	ServerID uuid.UUID
	Scope    Scope
	// OwnerID is the channel or assistant; the caller for a person's,
	// none for the organization's.
	OwnerID uuid.UUID
}

// Create binds a server to a scope the caller manages; runs in that
// scope may use it once their side is connected (or the server needs no
// sign-in).
func (s *Service) Create(ctx context.Context, in NewConnector) (Connector, error) {
	p, err := principal(ctx)
	if err != nil {
		return Connector{}, err
	}
	switch in.Scope {
	case ScopeOrganization:
		in.OwnerID = uuid.UUID{}
	case ScopePerson:
		in.OwnerID = p.UserID
	}
	if err := s.scopes.Manages(ctx, p, in.Scope, in.OwnerID); err != nil {
		return Connector{}, err
	}
	srv, err := s.store.Server(ctx, in.ServerID)
	if err != nil {
		return Connector{}, fmt.Errorf("%w: serverId: no such server in the catalog", ErrInvalidInput)
	}
	if srv.Kind == KindBuiltin {
		// It serves whoever connected it, in any run of theirs.
		return Connector{}, invalidField("serverId", "a server an admin added; a built-in connector is not bound")
	}
	c := Connector{ID: uuid.NewV7(), ServerID: srv.ID, Scope: in.Scope, OwnerID: in.OwnerID, CreatedBy: p.UserID, CreatedAt: s.now()}
	ev, err := s.event(ctx, c)
	if err != nil {
		return Connector{}, err
	}
	if err := s.store.InsertConnector(ctx, c, ev); err != nil {
		return Connector{}, err
	}
	s.recordConnector(ctx, audit.ConnectorCreated, c, srv.Name)
	return c, nil
}

// managed loads a connector the caller manages; any other is
// ErrNotFound.
func (s *Service) managed(ctx context.Context, id uuid.UUID) (identity.Principal, Connector, error) {
	p, err := principal(ctx)
	if err != nil {
		return identity.Principal{}, Connector{}, err
	}
	c, err := s.store.Connector(ctx, id)
	if err != nil {
		return identity.Principal{}, Connector{}, err
	}
	if err := s.scopes.Manages(ctx, p, c.Scope, c.OwnerID); err != nil {
		return identity.Principal{}, Connector{}, hidden(err)
	}
	return p, c, nil
}

// Connector is one connector the caller manages.
func (s *Service) Connector(ctx context.Context, id uuid.UUID) (Connector, error) {
	_, c, err := s.managed(ctx, id)
	return c, err
}

// Delete unbinds a connector; the skills it imported go with it.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	_, c, err := s.managed(ctx, id)
	if err != nil {
		return err
	}
	ev, err := s.event(ctx, c)
	if err != nil {
		return err
	}
	if err := s.store.DeleteConnector(ctx, id, ev); err != nil {
		return err
	}
	s.recordConnector(ctx, audit.ConnectorDeleted, c, "")
	return nil
}

// ImportSkills queues the import of the server's skills into the
// connector's scope; the work role runs it as the caller and the
// connector shows how it went.
func (s *Service) ImportSkills(ctx context.Context, id uuid.UUID) (Connector, error) {
	p, c, err := s.managed(ctx, id)
	if err != nil {
		return Connector{}, err
	}
	c.Import = Import{State: ImportQueued, Count: c.Import.Count}
	ev, err := s.event(ctx, c)
	if err != nil {
		return Connector{}, err
	}
	if err := s.store.SetImport(ctx, id, c.Import, ev); err != nil {
		return Connector{}, err
	}
	if err := s.queue.EnqueueImport(ctx, id, p.UserID, p.KeyID); err != nil {
		return Connector{}, err
	}
	return c, nil
}

// event is connector.updated for whoever manages the connector's scope.
func (s *Service) event(ctx context.Context, c Connector) (Event, error) {
	topics, err := s.scopes.Audience(ctx, c.Scope, c.OwnerID)
	return Event{Type: ConnectorUpdated, ID: c.ID, Scope: string(c.Scope), OwnerID: c.OwnerID, Topics: topics}, err
}

func (s *Service) recordConnector(ctx context.Context, action audit.Action, c Connector, server string) {
	details := map[string]string{"scope": string(c.Scope), "owner": ownerText(c.OwnerID), "server": c.ServerID.String()}
	if server != "" {
		details["serverName"] = server
	}
	s.record(ctx, action, "connectors/"+c.ID.String(), details)
}
