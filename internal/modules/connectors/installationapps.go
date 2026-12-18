// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// InstallationApp is the OAuth app an admin registered at a built-in
// connector's provider for the installation (Google's client of the
// organization): everyone signs in with it unless they bring their own
// (OwnApp). Its secret is sealed under SECRETS_KEK, bound to the server
// and the client, and never answered.
type InstallationApp struct {
	ServerID uuid.UUID
	ClientID string
	// Sealed holds the client secret.
	Sealed    []byte
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// NewInstallationApp is the client an admin enters and its secret.
type NewInstallationApp struct {
	ClientID     string
	ClientSecret string
}

// InstallationAppChanged is the module event a change of a built-in
// connector's installation app writes (module.Provides.Emits), on
// identity.ServerTopic alone: the modules that build on the connector
// hear it (the meetings module's calls with Google). Screens learn of it
// from the change's ServerUpdated.
const InstallationAppChanged = "connector.installation_app_changed"

// AppChange is InstallationAppChanged's payload:
// {"type":"connector.installation_app_changed","name":"google","removed":true}.
type AppChange struct {
	Type string `json:"type"`
	// Name is the built-in connector's name.
	Name string `json:"name"`
	// Removed is set when the app went, with the connections signed in
	// with it; unset, it was set up or replaced.
	Removed bool `json:"removed"`
}

// AppChangeOf reads InstallationAppChanged's payload.
func AppChangeOf(payload []byte) (AppChange, error) {
	var c AppChange
	err := json.Unmarshal(payload, &c)
	return c, err
}

// InstallationApp is a built-in connector's installation app, without
// its secret; admins only. ErrNotFound while nobody set it up.
func (s *Service) InstallationApp(ctx context.Context, serverID uuid.UUID) (InstallationApp, error) {
	if _, err := s.installationServer(ctx, serverID); err != nil {
		return InstallationApp{}, err
	}
	a, err := s.store.InstallationApp(ctx, serverID)
	a.Sealed = nil
	return a, err
}

// SetInstallationApp sets up a built-in connector's installation app or
// replaces it; admins only, never on a demo instance. A new client ends
// the connections signed in with the one it replaces, revoked as at
// RemoveInstallationApp: nobody refreshes them, and their people connect
// again.
func (s *Service) SetInstallationApp(ctx context.Context, serverID uuid.UUID, in NewInstallationApp) (InstallationApp, error) {
	if s.demo {
		return InstallationApp{}, fmt.Errorf("%w: a connector's app is off on a demo instance", ErrForbidden)
	}
	srv, err := s.installationServer(ctx, serverID)
	if err != nil {
		return InstallationApp{}, err
	}
	if s.secrets == nil {
		return InstallationApp{}, redact.Safe("connectors: SECRETS_KEK is not set, so no client secret is kept")
	}
	in.ClientID, in.ClientSecret = strings.TrimSpace(in.ClientID), strings.TrimSpace(in.ClientSecret)
	if err := checkClient(in.ClientID, in.ClientSecret); err != nil {
		return InstallationApp{}, err
	}
	p, _ := principal(ctx) // installationServer checked the caller
	a, ev, err := s.sealedApp(ctx, srv, in, p.UserID, AppChange{})
	if err != nil {
		return InstallationApp{}, err
	}
	conns, err := s.store.PutInstallationApp(ctx, a, ev)
	if err != nil {
		return InstallationApp{}, err
	}
	s.record(ctx, audit.ConnectorInstallationAppSet, installationTarget(serverID), map[string]string{"name": srv.Name, "clientId": a.ClientID})
	s.revoke(ctx, s.revocations(ctx, conns...))
	a.Sealed = nil
	return a, nil
}

// sealedApp is in as srv's installation app, its secret sealed, set by
// by now, with the event of its change.
func (s *Service) sealedApp(ctx context.Context, srv Server, in NewInstallationApp, by uuid.UUID, change AppChange) (InstallationApp, Event, error) {
	a := InstallationApp{ServerID: srv.ID, ClientID: in.ClientID, UpdatedBy: by, UpdatedAt: s.now()}
	var err error
	if a.Sealed, err = s.secrets.Seal(ctx, []byte(in.ClientSecret), installationBinding(a)...); err != nil {
		return InstallationApp{}, Event{}, err
	}
	ev, err := installationEvent(srv, change)
	return a, ev, err
}

// RemoveInstallationApp removes a built-in connector's installation app
// with its secret, and the connections signed in with it, whose grants
// it revokes afterwards: nobody refreshes them without the client. Those
// made with people's own apps stay. Admins only.
func (s *Service) RemoveInstallationApp(ctx context.Context, serverID uuid.UUID) error {
	srv, err := s.installationServer(ctx, serverID)
	if err != nil {
		return err
	}
	a, err := s.store.InstallationApp(ctx, serverID)
	if err != nil {
		return err
	}
	ev, err := installationEvent(srv, AppChange{Removed: true})
	if err != nil {
		return err
	}
	// The connections deleted, also one a sign-in saved just before.
	conns, err := s.store.DeleteInstallationApp(ctx, serverID, ev)
	if err != nil {
		return err
	}
	s.record(ctx, audit.ConnectorInstallationAppRemoved, installationTarget(serverID), map[string]string{"name": srv.Name, "clientId": a.ClientID})
	s.revoke(ctx, s.revocations(ctx, conns...))
	return nil
}

// HasInstallationApp tells whether the built-in connector name has its
// installation app; false while the organization has it off. It checks
// no caller: a module that builds on the connector asks it (the meetings
// module, whether Google Meet creates calls).
func (s *Service) HasInstallationApp(ctx context.Context, name string) (bool, error) {
	srv, err := s.builtinServer(ctx, name)
	if errors.Is(err, ErrNotFound) || err == nil && !srv.Enabled {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.hasInstallationApp(ctx, srv.ID)
}

// hasInstallationApp tells whether the server has its installation app.
func (s *Service) hasInstallationApp(ctx context.Context, serverID uuid.UUID) (bool, error) {
	_, err := s.store.InstallationApp(ctx, serverID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// installationServer is a built-in connector of the catalog, for an
// admin.
func (s *Service) installationServer(ctx context.Context, serverID uuid.UUID) (Server, error) {
	p, err := principal(ctx)
	if err != nil {
		return Server{}, err
	}
	if err := forbiddenUnless(p.ActsAsAdmin()); err != nil {
		return Server{}, err
	}
	srv, err := s.store.Server(ctx, serverID)
	if err != nil {
		return Server{}, err
	}
	if srv.Kind != KindBuiltin {
		return Server{}, invalidField("serverId", "a built-in connector")
	}
	return srv, nil
}

// installationClient is the installation's client at a built-in
// connector, its secret opened; ProblemNoClient while nobody set it up.
func (s *Service) installationClient(ctx context.Context, serverID uuid.UUID) (BuiltinClient, error) {
	a, err := s.store.InstallationApp(ctx, serverID)
	if errors.Is(err, ErrNotFound) || err == nil && s.secrets == nil {
		return BuiltinClient{}, failed(ProblemNoClient)
	}
	if err != nil {
		return BuiltinClient{}, err
	}
	secret, err := s.secrets.Open(ctx, a.Sealed, installationBinding(a)...)
	if err != nil {
		return BuiltinClient{}, err
	}
	return BuiltinClient{ID: a.ClientID, Secret: string(secret)}, nil
}

// installationBinding binds a secret to its server and client, so it
// opens for no other row.
func installationBinding(a InstallationApp) []string {
	return []string{"connector-installation-app", a.ServerID.String(), a.ClientID}
}

func installationTarget(serverID uuid.UUID) string {
	return "connector-servers/" + serverID.String() + "/installation-app"
}

// installationEvent tells everyone signed in that the catalog entry
// changed, as whether people connect with the installation's app is
// theirs to see, and the modules that build on the connector.
func installationEvent(srv Server, change AppChange) (Event, error) {
	change.Type, change.Name = InstallationAppChanged, srv.Name
	payload, err := json.Marshal(change)
	if err != nil {
		return Event{}, err
	}
	return Event{
		Type: ServerUpdated, ID: srv.ID, Scope: "organization", Topics: []string{chat.PublicChannels},
		Module: &ModuleEvent{Name: InstallationAppChanged, Payload: payload},
	}, nil
}
