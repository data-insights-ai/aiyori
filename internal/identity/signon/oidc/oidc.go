// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package oidc implements signon.Flow on rho-kit's auth/oauth2.Flow
// (docs/explanation/sign-on.md): the authorization code flow with PKCE, state, nonce, a
// browser binding cookie and RFC 9207 mix-up checks. It reads the claims
// identity needs and keeps no session.
package oidc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"uuid"

	kitoauth "github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/core/v2/secret"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/browser"
)

// scopes are what Aiyori asks a provider for: the subject (openid, added
// by rho-kit), the address and whether it is verified, and the name.
var scopes = []string{"email", "profile"}

// Flow is an signon.Flow.
type Flow struct{ flow *kitoauth.Flow }

// New returns a Flow keeping pending sign-ins in states; client makes the
// discovery, key and token calls (internal/app gives it the egress guard).
func New(states kitoauth.StateStore, client *http.Client, opts ...kitoauth.FlowOption) (*Flow, error) {
	flow, err := kitoauth.NewFlow(states, append([]kitoauth.FlowOption{kitoauth.WithFlowHTTPClient(client)}, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("oidc: %w", err)
	}
	return &Flow{flow: flow}, nil
}

func config(c signon.SignOnClient) kitoauth.Config {
	// UserInfo for Google alone: it keeps the picture out of some ID tokens,
	// and only its picture is taken (signon.admit), so no other provider is
	// sent the access token.
	cfg := kitoauth.Config{Issuer: c.Issuer, ClientID: c.ClientID, RedirectURL: c.RedirectURL, Scopes: scopes, UserInfo: c.Kind == signon.KindGoogle}
	if c.ClientSecret != "" {
		cfg.ClientSecret = secret.NewFromString(c.ClientSecret)
	}
	return cfg
}

// Start implements signon.Flow. A fresh sign-in (SignOnRequest.Fresh)
// asks the provider to authenticate the person again (prompt=login,
// max_age=0), which the flow's state keeps, and rho-kit refuses an ID
// token whose auth_time is older than the start; any other uses the
// provider's own session.
func (f *Flow) Start(ctx context.Context, b signon.Browser, req signon.SignOnRequest) (string, error) {
	w, r, err := browser.Open(ctx, b)
	if err != nil {
		return "", err
	}
	start := kitoauth.StartRequest{Config: config(req.Client), Key: req.Client.ProviderID.String(), Data: req.Data, RedirectTo: req.RedirectTo}
	if req.Fresh {
		start.Prompt, start.MaxAge = "login", new(0)
	}
	return f.flow.Start(w, r, start)
}

// Finish implements signon.Flow. A provider removed since the
// start is refused by the lookup.
func (f *Flow) Finish(ctx context.Context, b signon.Browser, client signon.ClientOf) (signon.SignOnAnswer, error) {
	w, r, err := browser.Open(ctx, b)
	if err != nil {
		return signon.SignOnAnswer{}, err
	}
	var providerID uuid.UUID
	res, err := f.flow.Finish(w, r, func(ctx context.Context, key string) (kitoauth.Config, error) {
		id, err := uuid.Parse(key)
		if err != nil {
			return kitoauth.Config{}, fmt.Errorf("oidc: provider key: %w", err)
		}
		providerID = id
		c, err := client(ctx, id)
		if err != nil {
			return kitoauth.Config{}, err
		}
		return config(c), nil
	})
	if err != nil {
		return signon.SignOnAnswer{}, err
	}
	return answerOf(providerID, res)
}

// answerOf is what signon reads of a verified sign-in at the provider
// providerID. The claims are the provider's JSON, of any shape: only a
// value of the type a claim has counts.
func answerOf(providerID uuid.UUID, res kitoauth.Result) (signon.SignOnAnswer, error) {
	answer := signon.SignOnAnswer{
		ProviderID: providerID, Data: res.Data, RedirectTo: res.RedirectTo, Issuer: res.Issuer, Subject: res.Subject, SID: res.SID,
	}
	answer.Email, _ = res.Claims["email"].(string)
	answer.Name, _ = res.Claims["name"].(string)
	answer.EmailVerified = verified(res.Claims["email_verified"])
	// The kind's claims (signon admits them by the provider's kind):
	// Google's hd and picture, Entra's tid, oid and xms_edov.
	answer.HostedDomain, _ = res.Claims["hd"].(string)
	answer.TenantID, _ = res.Claims["tid"].(string)
	answer.ObjectID, _ = res.Claims["oid"].(string)
	answer.EmailDomainVerified = verified(res.Claims["xms_edov"])
	answer.Groups, answer.GroupsOverage = groupsOf(res.Claims)
	answer.Picture, _ = res.Claims["picture"].(string)
	if answer.Picture == "" {
		// Google keeps it out of the ID token for some accounts.
		answer.Picture, _ = res.UserInfo["picture"].(string)
	}
	if answer.Subject == "" || len(answer.Subject) > 255 {
		return signon.SignOnAnswer{}, errors.New("oidc: the subject must have 1 to 255 bytes")
	}
	return answer, nil
}

// groupsOf reads the groups claim, strings only. Entra's groups overage,
// a token that names in _claim_names (or by hasgroups) where its groups
// are instead of listing them, is not followed: it is reported, and the
// person's groups stay as they are.
func groupsOf(claims map[string]any) ([]string, bool) {
	if names, ok := claims["_claim_names"].(map[string]any); ok && names["groups"] != nil || verified(claims["hasgroups"]) {
		return nil, true
	}
	raw, _ := claims["groups"].([]any)
	values := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			values = append(values, s)
		}
	}
	return signon.GroupClaimValues(values), false
}

// verified reads a boolean claim, which some providers send as a string.
func verified(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return b == "true"
	}
	return false
}

// VerifyLogout implements signon.Flow: rho-kit checks the token,
// records its jti in the pending sign-ins' Redis and then runs admit, whose
// refusal forgets the jti again.
func (f *Flow) VerifyLogout(ctx context.Context, client signon.SignOnClient, token string, admit func(context.Context, signon.SignOnLogout) error) error {
	_, err := f.flow.VerifyLogoutToken(ctx, kitoauth.Config{Issuer: client.Issuer, ClientID: client.ClientID}, token,
		func(ctx context.Context, t kitoauth.LogoutToken) error { return admit(ctx, logoutOf(t)) })
	if busy, ok := errors.AsType[*kitoauth.LogoutKeysBusyError](err); ok {
		return &identity.LogoutKeysBusyError{RetryAfter: busy.RetryAfter, Cause: errors.Unwrap(busy)}
	}
	switch {
	case errors.Is(err, kitoauth.ErrLogoutTokenInvalid):
		return fmt.Errorf("%w: %w", identity.ErrLogoutInvalid, err)
	case errors.Is(err, kitoauth.ErrLogoutTokenReplayed):
		return identity.ErrLogoutReplayed
	case errors.Is(err, kitoauth.ErrIssuerDiscovery):
		return fmt.Errorf("%w: %w", identity.ErrSignOnFailed, err)
	}
	return err
}

func logoutOf(t kitoauth.LogoutToken) signon.SignOnLogout {
	return signon.SignOnLogout{Issuer: t.Issuer, Subject: t.Subject, SID: t.SID}
}
