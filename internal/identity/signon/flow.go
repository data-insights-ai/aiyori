// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redirect"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
)

// SignOnClient is a provider as the flow needs it: the opened secret and
// the redirect URI. It lives only for one call.
type SignOnClient struct {
	ProviderID   uuid.UUID
	Kind         ProviderKind
	Issuer       string
	ClientID     string
	ClientSecret string
	// RedirectURL is the OpenID Connect redirect URI, or a saml
	// provider's ACS.
	RedirectURL string
	// SAML is the saml kind's identity provider and key; nil otherwise.
	SAML *SAMLClient
}

// SignOnRequest starts a sign-in; Data comes back with the answer.
type SignOnRequest struct {
	Client     SignOnClient
	Data       string
	RedirectTo string
	// Fresh asks the provider to authenticate the person again and
	// refuses an answer older than the start (SignOnStart.Fresh).
	Fresh bool
}

// SignOnAnswer is a verified sign-in at a provider.
type SignOnAnswer struct {
	ProviderID uuid.UUID
	Data       string
	RedirectTo string
	Issuer     string
	Subject    string
	// SID is the provider's session, or empty.
	SID           string
	Email         string
	EmailVerified bool
	Name          string
	// HostedDomain is Google's hd, the Workspace domain of the account;
	// empty for a consumer account.
	HostedDomain string
	// TenantID and ObjectID are Entra's tid and oid: the tenant and the
	// person in it, the same for every application.
	TenantID, ObjectID string
	// EmailDomainVerified is Entra's optional claim xms_edov: the
	// address's domain is one the tenant verified.
	EmailDomainVerified bool
	// Groups are the values of the group claim (OIDC groups, the SAML
	// groups attribute), GroupClaimValues; GroupsOverage that the claim
	// pointed elsewhere for them (Entra's groups overage), which is not
	// followed.
	Groups        []string
	GroupsOverage bool
	// Picture is Google's picture claim, the address of the person's
	// profile picture; admit drops it for every other kind.
	Picture string
}

// SignOnStart is what a sign-in from the sign-in or join page carries.
type SignOnStart struct {
	// InviteToken accepts an invitation with the provider's account.
	InviteToken string
	// DisplayName names a new account; empty takes the provider's name.
	DisplayName string
	// RedirectTo is an origin-relative path to return to.
	RedirectTo string
	// Fresh signs in again for a change that needs a recent sign-in: the
	// provider must authenticate the person anew (SignOnRequest.Fresh),
	// and only then does the session count as one (identity.FreshSession).
	Fresh bool
}

// SignOnOutcome is what the callback did. RedirectTo is where the
// browser goes next, an error included.
type SignOnOutcome struct {
	SignedIn   *identity.SignedIn
	Linked     bool
	RedirectTo string
}

// signOnIntent travels in the flow's state: the session cookie is
// SameSite=Strict and does not come along on the provider's redirect.
// User and Session are the browser's session at the start: the person
// who links, or the session a sign-in replaces (sessions.Start).
type signOnIntent struct {
	Kind     string    `json:"k"`
	InviteID uuid.UUID `json:"i,omitzero"`
	Name     string    `json:"n,omitempty"`
	User     uuid.UUID `json:"u,omitzero"`
	Session  uuid.UUID `json:"s,omitzero"`
	// Fresh is SignOnStart.Fresh, so the session it starts counts as a
	// recent sign-in.
	Fresh bool `json:"f,omitempty"`
}

// replaced is the browser's session when a sign-in or invitation's
// sign-on started, which its new session ends (sessions.Start).
func (i signOnIntent) replaced() identity.Principal {
	return identity.Principal{UserID: i.User, SessionID: i.Session}
}

const (
	intentSignIn = "sign-in"
	intentInvite = "invite"
	intentLink   = "link"
)

// LinkReturn is where a linking sign-in returns to.
const LinkReturn = "/settings/devices"

// StartSignOn begins a sign-in with a provider and returns the URL the
// browser goes to. With an invitation token it accepts that invitation.
func (s *Service) StartSignOn(ctx context.Context, browser Browser, providerID uuid.UUID, start SignOnStart) (string, error) {
	redirectTo, err := returnPath(start.RedirectTo)
	if err != nil {
		return "", err
	}
	intent, err := s.intentOf(ctx, start)
	if err != nil {
		return "", err
	}
	return s.startFlow(ctx, browser, providerID, intent, redirectTo)
}

// returnPath checks where a sign-on returns to: empty, or a path of
// Aiyori's own. The kit's flows would drop any other target silently; the
// API refuses it instead (422), so the caller learns of the mistake.
func returnPath(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	safe, ok := redirect.Relative(raw)
	if !ok || !strings.HasPrefix(safe, "/") {
		return "", fmt.Errorf("%w: redirectTo: a path of this site, starting with /", identity.ErrInvalidInput)
	}
	return safe, nil
}

// intentOf is what a sign-on from the sign-in or join page is for.
func (s *Service) intentOf(ctx context.Context, start SignOnStart) (signOnIntent, error) {
	held := sessions.Held(ctx)
	if start.InviteToken == "" {
		return signOnIntent{Kind: intentSignIn, User: held.UserID, Session: held.SessionID, Fresh: start.Fresh}, nil
	}
	invite, err := invitations.Usable(ctx, s.kernel, start.InviteToken)
	if err != nil {
		return signOnIntent{}, err
	}
	intent := signOnIntent{Kind: intentInvite, InviteID: invite.ID, User: held.UserID, Session: held.SessionID, Fresh: start.Fresh}
	if start.DisplayName != "" {
		if intent.Name, err = identity.NormalizeName("display name", start.DisplayName); err != nil {
			return signOnIntent{}, err
		}
	}
	return intent, nil
}

// StartSignOnLink begins linking the caller's account to a provider, from
// a browser session signed in within identity.FreshSession: a link is a
// way into the account.
func (s *Service) StartSignOnLink(ctx context.Context, browser Browser, providerID uuid.UUID) (string, error) {
	p, err := s.kernel.RequireFreshSession(ctx)
	if err != nil {
		return "", err
	}
	return s.startFlow(ctx, browser, providerID, signOnIntent{Kind: intentLink, User: p.UserID, Session: p.SessionID}, LinkReturn)
}

func (s *Service) startFlow(ctx context.Context, browser Browser, providerID uuid.UUID, intent signOnIntent, redirectTo string) (string, error) {
	client, err := s.signOnClient(ctx, providerID)
	if err != nil {
		return "", err
	}
	flow := s.flowOf(client.Kind)
	if flow == nil {
		return "", identity.ErrNotFound
	}
	if err := s.kernel.AllowStart(ctx, intent.Kind != intentSignIn); err != nil {
		return "", err
	}
	data, err := json.Marshal(intent)
	if err != nil {
		return "", fmt.Errorf("encode the sign-on intent: %w", err)
	}
	authURL, err := flow.Start(ctx, browser, SignOnRequest{Client: client, Data: string(data), RedirectTo: redirectTo, Fresh: intent.Fresh})
	if err != nil {
		return "", fmt.Errorf("%w: %w", identity.ErrSignOnFailed, err)
	}
	return authURL, nil
}

// flowOf is the flow a kind signs in with; nil when it is not configured.
func (s *Service) flowOf(kind ProviderKind) Flow {
	if kind == KindSAML {
		if s.saml == nil {
			return nil
		}
		return s.saml
	}
	return s.flow
}

// signOnClient loads a provider that signs in and opens its secret or
// key; a saml provider still waiting for its metadata is not found.
func (s *Service) signOnClient(ctx context.Context, providerID uuid.UUID) (SignOnClient, error) {
	p, err := s.store.SignOnProvider(ctx, providerID)
	if err != nil {
		return SignOnClient{}, err
	}
	if !p.Enabled() {
		return SignOnClient{}, identity.ErrNotFound
	}
	return s.clientOf(ctx, p)
}

// clientOf is p as a flow needs it, its secret or key opened.
func (s *Service) clientOf(ctx context.Context, p SignOnProvider) (SignOnClient, error) {
	var err error
	client := SignOnClient{ProviderID: p.ID, Kind: p.Kind, Issuer: p.Issuer, ClientID: p.ClientID, RedirectURL: s.SignOnRedirectURL(p.ID)}
	if p.Kind == KindSAML {
		client.RedirectURL = s.SAMLACSURL(p.ID)
		client.SAML, err = s.samlClient(ctx, p)
		return client, err
	}
	if p.HasSecret() {
		if s.secrets == nil {
			return SignOnClient{}, errors.New("identity: no key opens client secrets")
		}
		plain, err := s.secrets.Open(ctx, p.SealedSecret, providerTarget(p.ID))
		if err != nil {
			return SignOnClient{}, fmt.Errorf("open the client secret: %w", err)
		}
		client.ClientSecret = string(plain)
	}
	return client, nil
}

// FinishSignOn completes the sign-in the provider sent the browser back
// with: it signs in the linked account, accepts an invitation, creates an
// account where the rules allow it, or links the signed-in person.
// Failures are audited; the outcome says where the browser goes, an error
// included.
func (s *Service) FinishSignOn(ctx context.Context, browser Browser, userAgent string) (SignOnOutcome, error) {
	if s.flow == nil {
		return SignOnOutcome{}, identity.ErrSignOnFailed
	}
	return s.finishSignOn(ctx, s.flow, browser, userAgent, uuid.UUID{})
}

// finishSignOn completes a sign-in through flow, OpenID Connect's or
// SAML's; at, when not zero, is the provider whose address the answer
// came to, which must be the one whose request it answers.
func (s *Service) finishSignOn(ctx context.Context, flow Flow, browser Browser, userAgent string, at uuid.UUID) (SignOnOutcome, error) {
	provider, answer, err := s.finishFlow(ctx, flow, browser, at)
	if err != nil {
		s.signOnFailed(ctx, answer.ProviderID, err)
		return SignOnOutcome{RedirectTo: answer.RedirectTo}, err
	}
	var intent signOnIntent
	if err := json.Unmarshal([]byte(answer.Data), &intent); err != nil {
		return SignOnOutcome{}, fmt.Errorf("%w: intent: %w", identity.ErrSignOnFailed, err)
	}
	var outcome SignOnOutcome
	switch intent.Kind {
	case intentLink:
		outcome, err = s.linkFromFlow(ctx, intent, answer)
	case intentInvite:
		outcome, err = s.acceptFromFlow(ctx, provider, intent, arrival{answer, userAgent, intent.replaced(), intent.Fresh})
	default:
		outcome, err = s.signInFromFlow(ctx, provider, arrival{answer, userAgent, intent.replaced(), intent.Fresh})
	}
	if err != nil {
		s.signOnFailed(ctx, answer.ProviderID, err)
		return outcome, err
	}
	if outcome.SignedIn != nil {
		s.kernel.Record(ctx, identity.Principal{UserID: outcome.SignedIn.User.ID}, audit.SessionSignedIn, identity.SessionTarget(outcome.SignedIn.SessionID),
			map[string]string{"method": "sso", "provider": answer.ProviderID.String()})
		sessions.EndReplaced(ctx, s.kernel, *outcome.SignedIn)
		s.applyClaims(ctx, provider, answer, outcome.SignedIn.User)
		s.takePicture(ctx, answer, outcome.SignedIn.User.ID)
	}
	if outcome.Linked {
		// Linking proves the Google account as a sign-in does; a person who
		// links it and keeps using their passkey gets its picture too.
		s.takePicture(ctx, answer, intent.User)
	}
	return outcome, nil
}

// finishFlow verifies the provider's answer and checks it against the
// provider's kind (admit): an answer through one kind's flow for a
// provider of the other is refused.
func (s *Service) finishFlow(ctx context.Context, flow Flow, browser Browser, at uuid.UUID) (SignOnProvider, SignOnAnswer, error) {
	answer, err := flow.Finish(ctx, browser, s.signOnClient)
	if err != nil {
		return SignOnProvider{}, SignOnAnswer{}, fmt.Errorf("%w: %w", identity.ErrSignOnFailed, err)
	}
	if at != (uuid.UUID{}) && answer.ProviderID != at {
		return SignOnProvider{}, answer, identity.ErrSignOnRefused
	}
	provider, err := s.store.SignOnProvider(ctx, answer.ProviderID)
	if err != nil {
		return SignOnProvider{}, answer, fmt.Errorf("%w: the provider: %w", identity.ErrSignOnFailed, err)
	}
	if s.flowOf(provider.Kind) != flow {
		return SignOnProvider{}, answer, identity.ErrSignOnRefused
	}
	admitted, err := admit(provider, answer)
	if err != nil {
		return SignOnProvider{}, answer, err
	}
	return provider, admitted, nil
}

func (s *Service) signOnFailed(ctx context.Context, providerID uuid.UUID, err error) {
	details := map[string]string{"method": "sso", "reason": SignOnReason(err)}
	if providerID != (uuid.UUID{}) {
		details["provider"] = providerID.String()
	}
	s.kernel.Audit(ctx, audit.Entry{Action: audit.SessionSignInFailed, Target: "sessions", Outcome: audit.OutcomeFailure, Details: details})
}

// SignOnReason names why a sign-on failed, for the audit log and the
// sign-in page the browser returns to; it names no person.
func SignOnReason(err error) string {
	switch {
	case errors.Is(err, identity.ErrSignOnRefused):
		return "refused"
	case errors.Is(err, identity.ErrSignOnUnknown):
		return "unknown"
	case errors.Is(err, identity.ErrSignOnUnverified):
		return "unverified"
	case errors.Is(err, identity.ErrSignOnTaken):
		return "taken"
	case errors.Is(err, identity.ErrInviteInvalid):
		return "invite"
	case errors.Is(err, identity.ErrSignOnOtherAddress):
		return "address"
	}
	return "failed"
}
