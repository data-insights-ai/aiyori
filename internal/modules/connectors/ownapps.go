// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// OwnApp is an OAuth app a person registered at a built-in connector's
// provider for accounts the installation's app does not serve (a
// Workspace of their own, a private Gmail). Its secret is sealed under
// SECRETS_KEK, bound to the app, its owner, connector and client, and
// never answered; a connection signed in with it (AppOwn) has its client
// ID, by which it is found again.
type OwnApp struct {
	ID       uuid.UUID
	ServerID uuid.UUID
	OwnerID  uuid.UUID
	ClientID string
	// Sealed holds the client secret.
	Sealed    []byte
	CreatedAt time.Time
	UpdatedAt time.Time
	// Accounts are the owner's accounts connected with it, oldest first;
	// filled by OwnApps.
	Accounts []string
}

// BuiltinClient is the OAuth client a built-in connector's app signs in
// with: the installation's (InstallationApp), or a person's own (OwnApp)
// when Own is set.
type BuiltinClient struct {
	ID     string
	Secret string
	Own    bool
}

// NewOwnApp is an app a person enters: the connector, the client and its
// secret.
type NewOwnApp struct {
	ServerID     uuid.UUID
	ClientID     string
	ClientSecret string
}

// clientToken is an OAuth client ID or secret: printable, no spaces.
var clientToken = regexp.MustCompile(`^[\x21-\x7e]{1,255}$`)

// OwnApps lists the caller's own apps with the accounts connected with
// each.
func (s *Service) OwnApps(ctx context.Context) ([]OwnApp, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	apps, err := s.store.Apps(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	conns, err := s.store.Connections(ctx, SidePerson, []uuid.UUID{p.UserID})
	if err != nil {
		return nil, err
	}
	for i, a := range apps {
		for _, c := range conns {
			if a.uses(c) {
				apps[i].Accounts = append(apps[i].Accounts, c.Account)
			}
		}
		apps[i].Sealed = nil
	}
	return apps, nil
}

// AddOwnApp keeps an app the caller registered for a built-in connector
// whose admin lets people use their own. It creates access to accounts,
// so only a browser session adds one (ADR 0009).
func (s *Service) AddOwnApp(ctx context.Context, in NewOwnApp) (OwnApp, error) {
	p, err := sessionPrincipal(ctx)
	if err != nil {
		return OwnApp{}, err
	}
	if _, err := s.ownAppsServer(ctx, in.ServerID); err != nil {
		return OwnApp{}, err
	}
	in.ClientID, in.ClientSecret = strings.TrimSpace(in.ClientID), strings.TrimSpace(in.ClientSecret)
	if err := checkClient(in.ClientID, in.ClientSecret); err != nil {
		return OwnApp{}, err
	}
	now := s.now()
	a := OwnApp{ID: uuid.NewV7(), ServerID: in.ServerID, OwnerID: p.UserID, ClientID: in.ClientID, CreatedAt: now, UpdatedAt: now}
	if a.Sealed, err = s.secrets.Seal(ctx, []byte(in.ClientSecret), appBinding(a)...); err != nil {
		return OwnApp{}, err
	}
	if err := s.store.InsertApp(ctx, a, appEvent(a)); err != nil {
		return OwnApp{}, err
	}
	s.record(ctx, audit.ConnectorAppAdded, appTarget(a), map[string]string{"server": a.ServerID.String(), "clientId": a.ClientID})
	a.Sealed = nil
	return a, nil
}

// ReplaceOwnAppSecret replaces the secret of one of the caller's apps,
// when they rotated it at the provider; from a browser session, as
// adding one.
func (s *Service) ReplaceOwnAppSecret(ctx context.Context, id uuid.UUID, secret string) (OwnApp, error) {
	p, err := sessionPrincipal(ctx)
	if err != nil {
		return OwnApp{}, err
	}
	a, err := s.ownApp(ctx, p, id)
	if err != nil {
		return OwnApp{}, err
	}
	secret = strings.TrimSpace(secret)
	if err := checkClient(a.ClientID, secret); err != nil {
		return OwnApp{}, err
	}
	if a.Sealed, err = s.secrets.Seal(ctx, []byte(secret), appBinding(a)...); err != nil {
		return OwnApp{}, err
	}
	a.UpdatedAt = s.now()
	if err := s.store.SetAppSecret(ctx, a.ID, a.Sealed, a.UpdatedAt, appEvent(a)); err != nil {
		return OwnApp{}, err
	}
	s.record(ctx, audit.ConnectorAppSecretReplaced, appTarget(a), map[string]string{"server": a.ServerID.String(), "clientId": a.ClientID})
	a.Sealed = nil
	return a, nil
}

// RemoveOwnApp removes one of the caller's apps with its secret; while an
// account is connected with it, ErrConflict: disconnecting it first
// revokes its grant, which needs the app's client. Taking access away,
// an API key may do it.
func (s *Service) RemoveOwnApp(ctx context.Context, id uuid.UUID) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	a, err := s.ownApp(ctx, p, id)
	if err != nil {
		return err
	}
	if err := s.store.DeleteApp(ctx, id, appEvent(a)); err != nil {
		return err
	}
	s.record(ctx, audit.ConnectorAppRemoved, appTarget(a), map[string]string{"server": a.ServerID.String(), "clientId": a.ClientID})
	return nil
}

// ownApp is the caller's app by id; another person's is not found.
func (s *Service) ownApp(ctx context.Context, p identity.Principal, id uuid.UUID) (OwnApp, error) {
	a, err := s.store.App(ctx, id)
	if err == nil && a.OwnerID != p.UserID {
		err = ErrNotFound
	}
	return a, err
}

// ownAppsServer is a built-in connector the organization has on and lets
// people use their own apps at, with the sealer their secrets need.
func (s *Service) ownAppsServer(ctx context.Context, serverID uuid.UUID) (Server, error) {
	srv, err := s.store.Server(ctx, serverID)
	if err != nil {
		return Server{}, fmt.Errorf("%w: serverId: no such server in the catalog", ErrInvalidInput)
	}
	switch {
	case srv.Kind != KindBuiltin:
		return Server{}, invalidField("serverId", "a built-in connector")
	case !srv.Enabled:
		return Server{}, failed(ProblemDisabled)
	case !srv.OwnApps || s.secrets == nil:
		return Server{}, failed(ProblemOwnAppsOff)
	}
	return srv, nil
}

// clientOf is the client a person's own app gives a connection or a
// sign-in, its secret opened; ErrNotFound when the app is gone.
func (s *Service) clientOf(ctx context.Context, owner, serverID uuid.UUID, clientID string) (BuiltinClient, error) {
	if s.secrets == nil {
		return BuiltinClient{}, failed(ProblemOwnAppsOff)
	}
	a, err := s.store.AppOf(ctx, owner, serverID, clientID)
	if err != nil {
		return BuiltinClient{}, err
	}
	secret, err := s.secrets.Open(ctx, a.Sealed, appBinding(a)...)
	if err != nil {
		return BuiltinClient{}, err
	}
	return BuiltinClient{ID: a.ClientID, Secret: string(secret), Own: true}, nil
}

// connectionClient is the client a connection signed in with: the
// installation's, or its person's own, which while the admin lets nobody
// use their own apps is ProblemOwnAppsOff.
func (s *Service) connectionClient(ctx context.Context, srv Server, c Connection) (BuiltinClient, error) {
	if c.App != AppOwn {
		return s.installationClient(ctx, srv.ID)
	}
	if !srv.OwnApps {
		return BuiltinClient{}, failed(ProblemOwnAppsOff)
	}
	return s.clientOf(ctx, c.OwnerID, c.ServerID, c.ClientID)
}

// uses tells whether c signed in with the app.
func (a OwnApp) uses(c Connection) bool {
	return c.Side == SidePerson && c.OwnerID == a.OwnerID && c.ServerID == a.ServerID && c.App == AppOwn && c.ClientID == a.ClientID
}

// usable drops the connections made with own apps while the admin lets
// nobody use them: they stay, unused, until it is on again.
func usable(srv Server, conns []Connection) []Connection {
	if srv.OwnApps {
		return conns
	}
	return slices.DeleteFunc(conns, func(c Connection) bool { return c.App == AppOwn })
}

func checkClient(id, secret string) error {
	switch {
	case !clientToken.MatchString(id):
		return invalidField("clientId", "the app's client ID, 1 to 255 characters without spaces")
	case !clientToken.MatchString(secret):
		return invalidField("clientSecret", "the client's secret, 1 to 255 characters without spaces")
	}
	return nil
}

// appBinding binds a secret to its app, owner, connector and client, so
// it opens for no other row.
func appBinding(a OwnApp) []string {
	return []string{"connector-app", a.ID.String(), a.OwnerID.String(), a.ServerID.String(), a.ClientID}
}

func appTarget(a OwnApp) string { return "connector-apps/" + a.ID.String() }

// appEvent tells the owner alone.
func appEvent(a OwnApp) Event {
	return Event{Type: AppUpdated, ID: a.ID, Scope: string(SidePerson), OwnerID: a.OwnerID, Topics: []string{chat.UserTopic(a.OwnerID)}}
}
