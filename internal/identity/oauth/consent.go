// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/server/v2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// Consent is what the consent page shows of a request.
type Consent struct {
	ID          uuid.UUID
	Client      ClientSummary
	RedirectURI string
	// Scopes are those asked for that consent may grant; Refused those it
	// never grants. Both empty when the client asked for none.
	Scopes, Refused []string
	// Granted are the person's live grants for the client, so the page
	// shows only what is new.
	Granted    []identity.APIKey
	MayConsent bool
	// OwnerReading: the workspace lets a connected tool read for its owner
	// when asked, so the page offers "my message is the yes".
	OwnerReading bool
	ExpiresAt    time.Time
}

// Started is where a browser at the consent page goes: the consent, the
// client's redirect URI with an error once that URI is trusted, or the
// reason it cannot go back (server.Untrusted: the client, its redirect
// URI, or the workspace's mcpOAuth).
type Started struct {
	Consent    *Consent
	RedirectTo string
	Refused    string
}

// Start takes the authorization request the client sent the browser to
// the consent page with (its query), for a person in a browser session,
// and keeps it server-side for RequestLifetime.
func (s *Service) Start(ctx context.Context, query string) (Started, error) {
	p, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return Started{}, err
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		return Started{}, fmt.Errorf("%w: query: not a URL query", identity.ErrInvalidInput)
	}
	r, err := s.server.Authorize(ctx, q)
	if refused, ok := errors.AsType[*server.AuthorizeError](err); ok {
		if refused.Redirect != "" {
			return Started{RedirectTo: refused.Redirect}, nil
		}
		return Started{Refused: string(refused.Untrusted)}, nil
	}
	if err != nil {
		return Started{}, err
	}
	now := s.kernel.Now()
	req := Request{
		ID: uuid.New(), ClientID: r.Client.ID, UserID: p.UserID, RedirectURI: r.RedirectURI, Scopes: nonNil(r.Scopes), State: r.State,
		CodeChallenge: r.CodeChallenge, CreatedAt: now, ExpiresAt: now.Add(RequestLifetime),
	}
	if err := s.store.InsertOAuthRequest(ctx, req); err != nil {
		return Started{}, fmt.Errorf("keep the request: %w", err)
	}
	c, err := s.store.OAuthClientByID(ctx, req.ClientID)
	if err != nil {
		return Started{}, err
	}
	consent, err := s.consent(ctx, p, req, c)
	if err != nil {
		return Started{}, err
	}
	return Started{Consent: &consent}, nil
}

// Request is the request id for the consent page, to a person in a
// browser session; ErrNotFound for one that is unknown, approved, used or
// over.
func (s *Service) Request(ctx context.Context, id uuid.UUID) (Consent, error) {
	p, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return Consent{}, err
	}
	req, c, err := s.open(ctx, p.UserID, id)
	if err != nil {
		return Consent{}, err
	}
	return s.consent(ctx, p, req, c)
}

func (s *Service) consent(ctx context.Context, p identity.Principal, req Request, c identity.OAuthClient) (Consent, error) {
	w, err := s.store.Workspace(ctx)
	if err != nil {
		return Consent{}, fmt.Errorf("read the workspace: %w", err)
	}
	granted, err := s.store.GrantsOfClientByOwner(ctx, c.ID, p.UserID, s.kernel.Now())
	if err != nil {
		return Consent{}, err
	}
	out := Consent{
		ID: req.ID, Client: requestSummary(authorization(req, c)), RedirectURI: req.RedirectURI, Granted: granted,
		ExpiresAt: req.ExpiresAt, OwnerReading: w.MCPOwnerReading,
		MayConsent: !p.Guest() && w.ServiceAccountCreation.Allows(p) && w.AllowsClient(c) && c.DeletedAt == nil,
		Scopes:     []string{}, Refused: []string{},
	}
	settings := s.kernel.Settings()
	for _, scope := range req.Scopes {
		if settings.Grantable(scope) {
			out.Scopes = append(out.Scopes, scope)
		} else {
			out.Refused = append(out.Refused, scope)
		}
	}
	return out, nil
}

// authorization is a kept request as the kit's, for its code and answer.
func authorization(req Request, c identity.OAuthClient) server.AuthorizationRequest {
	return server.AuthorizationRequest{
		Client: toKitClient(c), RedirectURI: req.RedirectURI, Scopes: req.Scopes, State: req.State, CodeChallenge: req.CodeChallenge,
	}
}

// open is userID's open request and its client.
func (s *Service) open(ctx context.Context, userID, id uuid.UUID) (Request, identity.OAuthClient, error) {
	req, err := s.store.OAuthRequestByID(ctx, id)
	if err != nil {
		return Request{}, identity.OAuthClient{}, err
	}
	// Another person's request is unknown: a link to it sent to someone
	// else must not get their consent.
	if req.UserID != userID || req.CodeHash != nil || req.UsedAt != nil || expired(req.ExpiresAt, s.kernel.Now()) {
		return Request{}, identity.OAuthClient{}, identity.ErrNotFound
	}
	c, err := s.store.OAuthClientByID(ctx, req.ClientID)
	if err != nil {
		return Request{}, identity.OAuthClient{}, err
	}
	return req, c, nil
}

// Approval is what the person chose on the consent page.
type Approval struct {
	// ServiceAccountID is one of the person's own enabled service
	// accounts; or NewServiceAccount names one to create.
	ServiceAccountID  *uuid.UUID
	NewServiceAccount string
	Scopes            []string
	Channels          []uuid.UUID
	ExpiresAt         *time.Time
	// MessageIsYes: the person's own message to the tool is their yes to
	// reading for them (identity.APIKey.OwnerMessageYes); nil is no for a
	// new grant and keeps what a grant there is has.
	MessageIsYes *bool
}

// Approve lets the client act as one of the person's own service
// accounts, from a browser session signed in within FreshSession, and
// answers where the browser goes: the client's redirect URI with the
// code. The grant carries the scopes ticked, each one the client asked
// for (or any grantable one when it asked for none), never one consent
// does not grant. A grant there is for the client and account gets the
// scopes added and the person's MessageIsYes; its channels and end stay,
// so an approval naming them for it is refused rather than half applied.
func (s *Service) Approve(ctx context.Context, id uuid.UUID, a Approval) (string, error) {
	p, err := s.kernel.RequireFreshSession(ctx)
	if err != nil {
		return "", err
	}
	req, c, err := s.open(ctx, p.UserID, id)
	if err != nil {
		return "", err
	}
	w, err := s.store.Workspace(ctx)
	if err != nil {
		return "", fmt.Errorf("read the workspace: %w", err)
	}
	switch {
	case p.Guest(), !w.ServiceAccountCreation.Allows(p):
		return "", identity.ErrForbidden
	case !w.AllowsClient(c), c.DeletedAt != nil:
		return "", fmt.Errorf("%w: the workspace does not let this client sign in", identity.ErrForbidden)
	}
	if err := s.checkConsented(req, a.Scopes); err != nil {
		return "", err
	}
	account, created, err := s.account(ctx, p, a, c)
	if err != nil {
		return "", err
	}
	kr := authorization(req, c)
	details := map[string]string{
		"account": account.ID.String(), "client": c.ID, "provenHost": kr.ProvenHost(),
	}
	if created {
		details["created"] = "true"
	}
	key, to, err := s.grant(ctx, p, account, c, req, a, details)
	if err != nil && created {
		// The account is made before the grant's transaction (it records
		// its own audit entry) and after its rules are checked, so this is
		// the loser of two approvals of one request: its unused account is
		// disabled rather than left working.
		if _, end := s.accounts.DisableMyServiceAccount(ctx, account.ID); end != nil {
			err = errors.Join(err, fmt.Errorf("disable the account made for the consent: %w", end))
		}
	}
	if err != nil {
		return "", err
	}
	s.kernel.Record(ctx, p, audit.OAuthConsented, identity.KeyTarget(key.ID), details)
	return to, nil
}

// checkConsented accepts scopes consent grants, each one the client asked
// for unless it asked for none.
func (s *Service) checkConsented(req Request, scopes []string) error {
	if len(scopes) == 0 {
		return fmt.Errorf("%w: scopes: at least one", identity.ErrInvalidInput)
	}
	settings := s.kernel.Settings()
	for _, scope := range scopes {
		switch {
		case !settings.Grantable(scope):
			return fmt.Errorf("%w: scopes: %q is never granted to a connected tool", identity.ErrInvalidInput, scope)
		case len(req.Scopes) > 0 && !slices.Contains(req.Scopes, scope):
			return fmt.Errorf("%w: scopes: the client did not ask for %q", identity.ErrInvalidInput, scope)
		}
	}
	return nil
}

// account is the service account the tool acts as: one of p's own,
// enabled, or a new one of p's own named as asked, made only once the
// grant's own rules hold for it.
func (s *Service) account(ctx context.Context, p identity.Principal, a Approval, c identity.OAuthClient) (identity.User, bool, error) {
	switch {
	case a.ServiceAccountID != nil && a.NewServiceAccount != "":
		return identity.User{}, false, fmt.Errorf("%w: serviceAccountId or newServiceAccount, not both", identity.ErrInvalidInput)
	case a.ServiceAccountID != nil:
		u, err := s.store.UserByID(ctx, *a.ServiceAccountID)
		switch {
		case errors.Is(err, identity.ErrNotFound):
			return identity.User{}, false, fmt.Errorf("%w: serviceAccountId: not a service account of your own", identity.ErrInvalidInput)
		case err != nil:
			return identity.User{}, false, err
		case u.Kind != identity.KindService || u.OwnerID == nil || *u.OwnerID != p.UserID:
			return identity.User{}, false, fmt.Errorf("%w: serviceAccountId: not a service account of your own", identity.ErrInvalidInput)
		case u.Disabled:
			return identity.User{}, false, fmt.Errorf("%w: the service account is disabled", identity.ErrConflict)
		}
		return u, false, nil
	}
	if err := keys.CheckGrant(s.kernel, identity.RoleMember, identity.NewAPIKey{
		Scopes: a.Scopes, Channels: a.Channels, ExpiresAt: a.ExpiresAt,
	}); err != nil {
		return identity.User{}, false, err
	}
	name := a.NewServiceAccount
	if name == "" {
		name = c.Name
	}
	personal := true
	u, err := s.accounts.CreateServiceAccount(ctx, serviceaccounts.NewServiceAccount{DisplayName: name, Personal: &personal})
	return u, err == nil, err
}

// grant stores the grant of the consent, or adds the scopes to the one
// there is, with the request's code in the same transaction, and answers
// where the browser goes: the client's redirect URI with the code.
func (s *Service) grant(
	ctx context.Context, p identity.Principal, account identity.User, c identity.OAuthClient, req Request, a Approval,
	details map[string]string,
) (_ identity.APIKey, to string, err error) {
	now := s.kernel.Now()
	existing, err := s.store.GrantsOfClientByOwner(ctx, c.ID, p.UserID, now)
	if err != nil {
		return identity.APIKey{}, "", err
	}
	kr := authorization(req, c)
	// The person learns of every connection and every scope added by mail,
	// as of a key: one made with a stolen session does not stay unseen. The
	// mail names the proven host beside the name the client chose.
	notice := identity.Notice{UserID: p.UserID, Kind: identity.NoticeOAuthConsented, Name: c.Name + " (" + kr.ProvenHost() + ")"}
	mailed := false
	defer func() {
		if err == nil && mailed {
			s.kernel.Unsent(ctx, p, notice)
		}
	}()
	approve := func(ctx context.Context, tx Store, key identity.APIKey, yes, mail bool) error {
		code, redirect, err := s.server.NewCode(kr, key.ID.String(), req.ID.String())
		if err != nil {
			return err
		}
		if err := saveCode(ctx, tx, code); err != nil {
			return err
		}
		to = redirect
		details["messageIsYes"] = strconv.FormatBool(yes)
		if err := tx.SetGrantOwnerMessageYes(ctx, key.ID, yes); err != nil {
			return err
		}
		if mail {
			if err := s.kernel.Notify(ctx, tx, notice); err != nil {
				return err
			}
			mailed = true
		}
		return tx.MarkOAuthClientGranted(ctx, c.ID, now)
	}
	if i := slices.IndexFunc(existing, func(k identity.APIKey) bool { return k.UserID == account.ID }); i >= 0 {
		notice.Kind = identity.NoticeOAuthScopesAdded
		key, err := s.widen(ctx, p, account, existing[i], a, approve, details)
		return key, to, err
	}
	key, err := keys.IssueGrant(ctx, s.kernel, p, account, identity.NewAPIKey{
		Name: c.Name, Scopes: slices.Sorted(slices.Values(a.Scopes)), Channels: a.Channels, ExpiresAt: a.ExpiresAt,
	}, c.ID, func(ctx context.Context, tx identity.Store, key identity.APIKey) error {
		own, ok := tx.(Store)
		if !ok {
			return fmt.Errorf("oauth: the store %T has no OAuth tables", tx)
		}
		return approve(ctx, own, key, maybe.Value(a.MessageIsYes), true)
	})
	if err != nil {
		return identity.APIKey{}, "", err
	}
	details["scopes"] = strings.Join(key.Scopes, ",")
	if key.Channels != nil {
		details["channels"] = identity.KeyDetails(key)["channels"]
	}
	return key, to, nil
}

// Refuse refuses a request for a person in a browser session and answers
// where the browser goes: back to the client with access_denied.
func (s *Service) Refuse(ctx context.Context, id uuid.UUID) (string, error) {
	p, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return "", err
	}
	req, c, err := s.open(ctx, p.UserID, id)
	if err != nil {
		return "", err
	}
	if err := s.store.DeleteOAuthRequest(ctx, req.ID); err != nil {
		return "", err
	}
	kr := authorization(req, c)
	s.kernel.Record(ctx, p, audit.OAuthRefused, ClientTarget(c.ID), map[string]string{"client": c.ID, "provenHost": kr.ProvenHost()})
	return s.server.Deny(kr), nil
}

// ClientTarget is a client as an audit target.
func ClientTarget(id string) string { return "oauth-clients/" + id }

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
