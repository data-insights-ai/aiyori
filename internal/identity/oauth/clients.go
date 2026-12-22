// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/server/v2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ClientSummary is what a person sees of a client: never its name alone,
// always the host Aiyori could prove, and whether it can tell which app
// this is (server.Client.Confirmed).
type ClientSummary struct {
	ID, Name, ProvenHost string
	Confirmed            bool
	Source               identity.OAuthSource
}

// summary is what listings show of a client.
func summary(c identity.OAuthClient) ClientSummary {
	k := toKitClient(c)
	return ClientSummary{ID: c.ID, Name: c.Name, ProvenHost: k.ProvenHost(), Confirmed: k.Confirmed(), Source: c.Source}
}

// requestSummary is what consent shows: the host the code would go to.
func requestSummary(r server.AuthorizationRequest) ClientSummary {
	return ClientSummary{
		ID: r.Client.ID, Name: r.Client.Name, ProvenHost: r.ProvenHost(), Confirmed: r.Client.Confirmed(),
		Source: identity.OAuthSource(r.Client.Source),
	}
}

// GrantClient is what a key listing shows of a grant's client, with the
// end of a standing delegation to read for the owner.
type GrantClient struct {
	ClientSummary
	OwnerAccessUntil *time.Time
}

// ClientsOf are the clients of the grants among keys, by key: a listing
// shows a connected tool by its client, never as an unnamed key.
func (s *Service) ClientsOf(ctx context.Context, keys []identity.APIKey) (map[uuid.UUID]GrantClient, error) {
	var ids []string
	var grants []uuid.UUID
	for _, k := range keys {
		if k.ClientID != nil {
			ids, grants = append(ids, *k.ClientID), append(grants, k.ID)
		}
	}
	if len(grants) == 0 {
		return nil, nil
	}
	clients, err := s.store.OAuthClientsByIDs(ctx, slices.Compact(slices.Sorted(slices.Values(ids))))
	if err != nil {
		return nil, err
	}
	standing, err := s.store.StandingOwnerAccessOf(ctx, grants, s.kernel.Now())
	if err != nil {
		return nil, err
	}
	byID := make(map[string]identity.OAuthClient, len(clients))
	for _, c := range clients {
		byID[c.ID] = c
	}
	out := make(map[uuid.UUID]GrantClient, len(grants))
	for _, k := range keys {
		if k.ClientID == nil {
			continue
		}
		g := GrantClient{ClientSummary: summary(byID[*k.ClientID])}
		g.ID = *k.ClientID
		if until, ok := standing[k.ID]; ok {
			g.OwnerAccessUntil = &until
		}
		out[k.ID] = g
	}
	return out, nil
}

// NewClient is a client an admin registers in advance.
type NewClient struct {
	Name         string
	RedirectURIs []string
	// Confidential gives it a secret, shown once.
	Confidential bool
}

// RegisteredClient is a client registered in advance, with its secret
// when it was just made confidential.
type RegisteredClient struct {
	Client identity.OAuthClient
	Secret string
}

// Clients are the clients registered in advance, to an admin (an admin's
// key too: listing grants no access).
func (s *Service) Clients(ctx context.Context) ([]identity.OAuthClient, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.store.RegisteredOAuthClients(ctx)
}

// RegisterClient registers a client in advance (docs/explanation/mcp-oauth.md): only from an
// admin's browser session signed in within FreshSession, since it lets
// the client sign in under mcpOAuth hosts and shows it as confirmed at
// consent. Audited, and mailed to every admin.
func (s *Service) RegisterClient(ctx context.Context, n NewClient) (RegisteredClient, error) {
	p, err := s.freshAdmin(ctx)
	if err != nil {
		return RegisteredClient{}, err
	}
	name, err := checkClient(n.Name, n.RedirectURIs)
	if err != nil {
		return RegisteredClient{}, err
	}
	now := s.kernel.Now()
	c := identity.OAuthClient{
		ID: uuid.New().String(), Source: identity.OAuthSourceRegistered, Name: name, RedirectURIs: n.RedirectURIs, CreatedAt: now, FetchedAt: now,
	}
	var secret string
	if n.Confidential {
		if secret, c.SecretHash, err = s.server.NewClientSecret(); err != nil {
			return RegisteredClient{}, err
		}
	}
	var told []identity.Notice
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.InsertOAuthClient(ctx, c); err != nil {
			return fmt.Errorf("register client: %w", err)
		}
		told, err = s.tellAdmins(ctx, tx, identity.NoticeOAuthClientRegistered, c.Name)
		return err
	})
	if err != nil {
		return RegisteredClient{}, err
	}
	s.kernel.Record(ctx, p, audit.OAuthClientRegistered, ClientTarget(c.ID), map[string]string{
		"client": c.ID, "redirectUris": strings.Join(c.RedirectURIs, " "), "confidential": strconv.FormatBool(n.Confidential),
	})
	for _, notice := range told {
		s.kernel.Unsent(ctx, p, notice)
	}
	return RegisteredClient{Client: c, Secret: secret}, nil
}

// ClientChange is what an admin changes of a client registered in
// advance; nil leaves it.
type ClientChange struct {
	Name         *string
	RedirectURIs []string
}

// ChangeClient changes a client registered in advance, from an admin's
// fresh browser session; its grants stay.
func (s *Service) ChangeClient(ctx context.Context, id string, ch ClientChange) (identity.OAuthClient, error) {
	p, err := s.freshAdmin(ctx)
	if err != nil {
		return identity.OAuthClient{}, err
	}
	c, err := s.registeredClient(ctx, id)
	if err != nil {
		return identity.OAuthClient{}, err
	}
	if ch.Name != nil {
		c.Name = *ch.Name
	}
	if ch.RedirectURIs != nil {
		c.RedirectURIs = ch.RedirectURIs
	}
	if c.Name, err = checkClient(c.Name, c.RedirectURIs); err != nil {
		return identity.OAuthClient{}, err
	}
	var told []identity.Notice
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.UpdateRegisteredOAuthClient(ctx, c); err != nil {
			return err
		}
		told, err = s.tellAdmins(ctx, tx, identity.NoticeOAuthClientChanged, c.Name)
		return err
	})
	if err != nil {
		return identity.OAuthClient{}, err
	}
	s.kernel.Record(ctx, p, audit.OAuthClientChanged, ClientTarget(c.ID), map[string]string{
		"client": c.ID, "redirectUris": strings.Join(c.RedirectURIs, " "),
	})
	for _, notice := range told {
		s.kernel.Unsent(ctx, p, notice)
	}
	return c, nil
}

// tellAdmins mails every enabled admin kind about the client named name,
// in tx: registering or changing a client creates access (docs/explanation/mcp-oauth.md).
func (s *Service) tellAdmins(ctx context.Context, tx Store, kind identity.NoticeKind, name string) ([]identity.Notice, error) {
	admins, err := tx.EnabledWithRole(ctx, identity.RoleAdmin)
	if err != nil {
		return nil, fmt.Errorf("list the admins: %w", err)
	}
	told := make([]identity.Notice, 0, len(admins))
	for _, admin := range admins {
		notice := identity.Notice{UserID: admin, Kind: kind, Name: name}
		if err := s.kernel.Notify(ctx, tx, notice); err != nil {
			return nil, err
		}
		told = append(told, notice)
	}
	return told, nil
}

// DeleteClient deletes a client registered in advance, for an admin (an
// admin's key too: deleting takes access away); its grants end with it.
func (s *Service) DeleteClient(ctx context.Context, id string) error {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	if _, err := s.registeredClient(ctx, id); err != nil {
		return err
	}
	now := s.kernel.Now()
	var ended []identity.APIKey
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.DeleteRegisteredOAuthClient(ctx, id, now); err != nil {
			return err
		}
		var err error
		if ended, err = tx.RevokeGrantsOfClient(ctx, id, now); err != nil {
			return err
		}
		for _, key := range ended {
			if err := endedWith(ctx, tx, key, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.OAuthClientDeleted, ClientTarget(id), map[string]string{"client": id, "grants": strconv.Itoa(len(ended))})
	for _, key := range ended {
		s.kernel.Audit(ctx, audit.Entry{
			Action: audit.OAuthGrantEnded, Actor: key.UserID, KeyID: key.ID, Target: identity.KeyTarget(key.ID), Outcome: audit.OutcomeSuccess,
			Details: grantDetails(key, "client_deleted"),
		})
		s.kernel.KeyRevoked(ctx, key.UserID)
	}
	return nil
}

// freshAdmin is the caller if an admin in a browser session signed in
// within FreshSession.
func (s *Service) freshAdmin(ctx context.Context) (identity.Principal, error) {
	return s.kernel.RequireFreshAdminSession(ctx)
}

func (s *Service) registeredClient(ctx context.Context, id string) (identity.OAuthClient, error) {
	c, err := s.store.OAuthClientByID(ctx, id)
	if err != nil {
		return identity.OAuthClient{}, err
	}
	if c.Source != identity.OAuthSourceRegistered || c.DeletedAt != nil {
		return identity.OAuthClient{}, identity.ErrNotFound
	}
	return c, nil
}

// checkClient checks an admin's client with the protocol's rules and
// returns its clean name.
func checkClient(name string, redirects []string) (string, error) {
	if _, err := (server.ClientMetadata{ClientName: name, RedirectURIs: redirects}).Check(); err != nil {
		return "", fmt.Errorf("%w: %s", identity.ErrInvalidInput, err.Error())
	}
	clean := identity.CleanText(name, 100)
	if clean == "" {
		return "", fmt.Errorf("%w: name: one line of 1 to 100 characters", identity.ErrInvalidInput)
	}
	return clean, nil
}
