// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Personal are a person's own connectors, connections and apps for
// their export (ADR 0016), with the servers they name; never a token or
// a secret.
type Personal struct {
	Servers     map[uuid.UUID]Server
	Connectors  []Connector
	Connections []Connection
	Apps        []OwnApp
}

// PersonalData is a person's own connectors and connections. It checks
// no caller: compliance exports only the caller's own data.
func (s *Service) PersonalData(ctx context.Context, userID uuid.UUID) (Personal, error) {
	out := Personal{Servers: map[uuid.UUID]Server{}}
	var err error
	if out.Connectors, err = s.store.Connectors(ctx, ScopePerson, []uuid.UUID{userID}); err != nil {
		return Personal{}, err
	}
	if out.Connections, err = s.store.Connections(ctx, SidePerson, []uuid.UUID{userID}); err != nil {
		return Personal{}, err
	}
	if out.Apps, err = s.store.Apps(ctx, userID); err != nil {
		return Personal{}, err
	}
	for i := range out.Apps {
		out.Apps[i].Sealed = nil
	}
	servers, err := s.store.Servers(ctx)
	if err != nil {
		return Personal{}, err
	}
	for _, srv := range servers {
		out.Servers[srv.ID] = srv
	}
	for i := range out.Connections {
		out.Connections[i].Sealed = nil
	}
	return out, nil
}

// EraseOf removes a deleted person's own connectors, with the skills they
// imported, their connections, whose tokens it revokes afterwards, and
// their own apps with their secrets.
// Connections they made for a channel or the organization stay with that
// side.
func (s *Service) EraseOf(ctx context.Context, userID uuid.UUID) error {
	conns, err := s.store.Connections(ctx, SidePerson, []uuid.UUID{userID})
	if err != nil {
		return err
	}
	pending := s.revocations(ctx, conns...)
	if err := s.store.ErasePerson(ctx, userID); err != nil {
		return err
	}
	s.revoke(ctx, pending)
	return nil
}

// AccountDisabled hears account.disabled (module.Hear): a disabled
// person's own connections go at once, their tokens revoked, so nothing
// acts as them in their accounts any more. It runs without a caller and
// checks none; removing them twice is no error.
func (s *Service) AccountDisabled(ctx context.Context, payload []byte) error {
	ids, err := module.ParseEventIDs(payload)
	if err != nil || ids.UserID == (uuid.UUID{}) {
		return err
	}
	conns, err := s.store.Connections(ctx, SidePerson, []uuid.UUID{ids.UserID})
	if err != nil {
		return err
	}
	pending := s.revocations(ctx, conns...)
	topics := []string{chat.UserTopic(ids.UserID)}
	for _, c := range conns {
		if err := s.store.DeleteConnection(ctx, c.ID, connectionEvent(c, topics)); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		s.record(ctx, audit.ConnectorDisconnected, "connector-connections/"+c.ID.String(), map[string]string{
			"server": c.ServerID.String(), "side": string(c.Side), "owner": ownerText(c.OwnerID), "reason": "account_disabled",
		})
	}
	s.revoke(ctx, pending)
	return nil
}
