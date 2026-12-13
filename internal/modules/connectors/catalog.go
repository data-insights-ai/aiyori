// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// NewServer is an entry an admin adds to the catalog.
type NewServer struct {
	Name        string
	Title       string
	Description string
	URL         string
	// Kind is KindMCP when empty; KindBuiltin is refused.
	Kind     Kind
	Auth     Auth
	ClientID string
	Scopes   []string
	// ChannelsUseOrganization: Server.ChannelsUseOrganization.
	ChannelsUseOrganization bool
}

// The bounds of an entry.
const (
	maxServerName = 32
	maxTitle      = 80
	maxDesc       = 1000
	maxURL        = 2048
	maxClientID   = 512
	maxScopes     = 20
	maxScope      = 200
)

var (
	serverName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	scopeToken = regexp.MustCompile(`^[\x21\x23-\x5b\x5d-\x7e]+$`)
)

func invalidField(field, want string) error {
	return fmt.Errorf("%w: %s must be %s", ErrInvalidInput, field, want)
}

// Servers is the catalog, for everyone signed in: who connects needs to
// see what they may connect to.
func (s *Service) Servers(ctx context.Context) ([]Server, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	return s.store.Servers(ctx)
}

// CreateServer adds an entry to the catalog; admins only, and never on a
// demo instance.
func (s *Service) CreateServer(ctx context.Context, in NewServer) (Server, error) {
	if s.demo {
		return Server{}, fmt.Errorf("%w: a connector server is off on a demo instance", ErrForbidden)
	}
	p, err := principal(ctx)
	if err != nil {
		return Server{}, err
	}
	if err := forbiddenUnless(p.ActsAsAdmin()); err != nil {
		return Server{}, err
	}
	if err := in.check(); err != nil {
		return Server{}, err
	}
	// A new server is on, with its own apps: what the table's defaults store.
	srv := Server{
		ID: uuid.NewV7(), Name: in.Name, Title: in.Title, Description: in.Description, URL: in.URL, Kind: in.Kind, Auth: in.Auth,
		ClientID: in.ClientID, Scopes: in.Scopes, ChannelsUseOrganization: in.ChannelsUseOrganization, Enabled: true, OwnApps: true,
		CreatedBy: p.UserID, CreatedAt: s.now(),
	}
	if err := s.store.InsertServer(ctx, srv, serverEvent(srv.ID)); err != nil {
		return Server{}, err
	}
	s.record(ctx, audit.ConnectorServerCreated, "connector-servers/"+srv.ID.String(),
		map[string]string{
			"name": srv.Name, "url": srv.URL, "kind": string(srv.Kind), "auth": string(srv.Auth),
			"channelsUseOrganization": strconv.FormatBool(srv.ChannelsUseOrganization),
		})
	return srv, nil
}

// DeleteServer removes an entry; its connectors, the skills they
// imported and its connections go with it, and then their tokens are
// revoked. Admins only.
func (s *Service) DeleteServer(ctx context.Context, id uuid.UUID) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	if err := forbiddenUnless(p.ActsAsAdmin()); err != nil {
		return err
	}
	srv, err := s.store.Server(ctx, id)
	if err != nil {
		return err
	}
	if srv.Kind == KindBuiltin {
		return invalidField("serverId", "a server an admin added; a built-in connector is turned off instead")
	}
	conns, err := s.store.ServerConnections(ctx, id)
	if err != nil {
		return err
	}
	pending := s.revocations(ctx, conns...)
	if err := s.store.DeleteServer(ctx, id, serverEvent(id)); err != nil {
		return err
	}
	s.record(ctx, audit.ConnectorServerDeleted, "connector-servers/"+id.String(), map[string]string{"name": srv.Name, "url": srv.URL})
	s.revoke(ctx, pending)
	return nil
}

// ServerChange is what an admin changes of a catalog entry; nil keeps
// it.
type ServerChange struct {
	// ChannelsUseOrganization: Server.ChannelsUseOrganization.
	ChannelsUseOrganization *bool
	// Enabled: Server.Enabled, of a built-in connector only.
	Enabled *bool
	// OwnApps: Server.OwnApps, of a built-in connector only.
	OwnApps *bool
}

// UpdateServer changes an entry; admins only. Whether channels may use
// the organization's connection decides whose account a channel's runs
// reach, and whether a built-in connector is on, or lets people use
// their own apps, whether anyone's runs read their account there, so each change is audited. Turned off, a
// built-in connector keeps its connections, unused until it is on again.
func (s *Service) UpdateServer(ctx context.Context, id uuid.UUID, in ServerChange) (Server, error) {
	p, err := principal(ctx)
	if err != nil {
		return Server{}, err
	}
	if err := forbiddenUnless(p.ActsAsAdmin()); err != nil {
		return Server{}, err
	}
	srv, err := s.store.Server(ctx, id)
	if err != nil {
		return Server{}, err
	}
	if (in.Enabled != nil || in.OwnApps != nil) && srv.Kind != KindBuiltin {
		return Server{}, invalidField("enabled and ownApps", "set for a built-in connector alone")
	}
	for _, f := range []struct {
		name string
		to   *bool
		at   *bool
		set  func(context.Context, uuid.UUID, bool, Event) error
	}{
		{"channelsUseOrganization", in.ChannelsUseOrganization, &srv.ChannelsUseOrganization, s.store.SetChannelsUseOrganization},
		{"enabled", in.Enabled, &srv.Enabled, s.store.SetServerEnabled},
		{"ownApps", in.OwnApps, &srv.OwnApps, s.store.SetServerOwnApps},
	} {
		if f.to == nil || *f.to == *f.at {
			continue
		}
		*f.at = *f.to
		if err := f.set(ctx, id, *f.to, serverEvent(id)); err != nil {
			return Server{}, err
		}
		s.record(ctx, audit.ConnectorServerUpdated, "connector-servers/"+id.String(), map[string]string{"name": srv.Name, f.name: strconv.FormatBool(*f.to)})
	}
	return srv, nil
}

// serverEvent tells everyone signed in: the catalog is everyone's to read.
func serverEvent(id uuid.UUID) Event {
	return Event{Type: ServerUpdated, ID: id, Scope: "organization", Topics: []string{chat.PublicChannels}}
}

func (in *NewServer) check() error {
	in.Title, in.Description, in.ClientID = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description), strings.TrimSpace(in.ClientID)
	switch {
	case len(in.Name) > maxServerName || !serverName.MatchString(in.Name):
		return invalidField("name", fmt.Sprintf("1 to %d lowercase letters, digits and single hyphens", maxServerName))
	case in.Title == "" || utf8.RuneCountInString(in.Title) > maxTitle:
		return invalidField("title", fmt.Sprintf("1 to %d characters", maxTitle))
	case utf8.RuneCountInString(in.Description) > maxDesc:
		return invalidField("description", fmt.Sprintf("at most %d characters", maxDesc))
	}
	if err := in.checkAuth(); err != nil {
		return err
	}
	for _, sc := range in.Scopes {
		if len(sc) > maxScope || !scopeToken.MatchString(sc) {
			return invalidField("scopes", "OAuth scope tokens")
		}
	}
	return checkURL(in.URL)
}

// checkURL wants an https URL with a host and no user information, so a
// person sees a mistake at once; the egress guard decides at each call
// what is reachable (ADR 0013).
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxURL || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return invalidField("url", "an https URL with a host, without user information or fragment")
	}
	return nil
}

// checkAuth wants a kind and a way to sign in that fit together: an
// A2A agent has no OAuth sign-in Aiyori follows (ADR 0010), so it takes
// a credential or none; a client ID and scopes are OAuth's alone. A
// built-in connector comes with Aiyori, so no admin adds one.
func (in *NewServer) checkAuth() error {
	if in.Kind == "" {
		in.Kind = KindMCP
	}
	switch {
	case in.Kind != KindMCP && in.Kind != KindA2A:
		return invalidField("kind", "mcp or a2a")
	case in.Auth != AuthOAuth && in.Auth != AuthToken && in.Auth != AuthNone:
		return invalidField("auth", "oauth, token or none")
	case in.Kind == KindA2A && in.Auth == AuthOAuth:
		return invalidField("auth", "token or none for an A2A agent")
	case len(in.ClientID) > maxClientID || in.Auth != AuthOAuth && in.ClientID != "":
		return invalidField("clientId", fmt.Sprintf("at most %d characters, and only for oauth", maxClientID))
	case len(in.Scopes) > maxScopes || in.Auth != AuthOAuth && len(in.Scopes) > 0:
		return invalidField("scopes", fmt.Sprintf("at most %d, and only for oauth", maxScopes))
	}
	return nil
}

// BuiltinEntry is a built-in connector's catalog entry. ID stays the
// same for good: the connections and apps reference it. Accesses are
// what a person may grant at consent.
type BuiltinEntry struct {
	ID                       uuid.UUID
	Name, Title, Description string
	Accesses                 []string
}

// Provide adds a module's built-in connector, while the modules are
// built, and writes its catalog entry once the api runs (putEntry).
func (s *Service) Provide(b Builtin) {
	e := b.Entry()
	s.builtins[e.Name] = b
	if s.background != nil {
		//always-on: it writes a built-in connector's catalog entry once at start, no outside work
		s.background("connector-entry-"+e.Name, func(ctx context.Context) error {
			s.putEntry(ctx, e)
			return nil
		})
	}
}

// putEntry writes a built-in connector's catalog entry as its module
// says: a new one on, taking own apps; an existing one keeps its id and
// the admin's settings. A failure, such as a remote server an admin
// gave its name, is logged and leaves the entry as it was; the next
// start writes it again.
func (s *Service) putEntry(ctx context.Context, e BuiltinEntry) {
	srv := Server{
		ID: e.ID, Name: e.Name, Title: e.Title, Description: e.Description, Kind: KindBuiltin, Auth: AuthOAuth,
		Accesses: e.Accesses, CreatedAt: s.now(),
	}
	if err := s.store.PutBuiltinServer(ctx, srv); err != nil {
		s.log.LogAttrs(ctx, slog.LevelError, "write a built-in connector's catalog entry", slog.String("name", e.Name), slog.Any("error", err))
	}
}

// builtinOf is the provider of a built-in catalog entry; ErrNotFound for
// a remote one or one whose module is not built.
func (s *Service) builtinOf(srv Server) (Builtin, error) {
	b, ok := s.builtins[srv.Name]
	if srv.Kind != KindBuiltin || !ok {
		return nil, ErrNotFound
	}
	return b, nil
}

// builtinServer is the catalog entry of a built-in connector by name.
func (s *Service) builtinServer(ctx context.Context, name string) (Server, error) {
	list, err := s.store.Servers(ctx)
	if err != nil {
		return Server{}, err
	}
	i := slices.IndexFunc(list, func(srv Server) bool { return srv.Kind == KindBuiltin && srv.Name == name })
	if i < 0 {
		return Server{}, ErrNotFound
	}
	return list[i], nil
}
