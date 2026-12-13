// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/server/v2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

const (
	redirect = "https://tool.example.org/back"
	verifier = "a-verifier-that-is-long-enough-for-pkce-0123456789"
)

// world is a person who connects a dynamically registered client to a
// new service account of their own.
type world struct {
	h      *identitytest.Stack
	s      *oauth.Service
	person identity.SignedIn
	client server.Registration
}

func newWorld(t *testing.T, opts ...identity.Option) world {
	t.Helper()
	h := identitytest.NewStack(t, opts...)
	s, err := oauth.New(h.Service, h.Store)
	if err != nil {
		t.Fatal(err)
	}
	client, err := s.Server().Register(context.Background(), server.ClientMetadata{RedirectURIs: []string{redirect}, ClientName: "Tool"})
	if err != nil {
		t.Fatal(err)
	}
	return world{h: h, s: s, person: h.Member(), client: client}
}

func challenge(v string) string {
	sum := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func query(clientID, redirectURI, scope string) string {
	return url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirectURI}, "scope": {scope}, "state": {"st"},
		"code_challenge": {challenge(verifier)}, "code_challenge_method": {"S256"},
	}.Encode()
}

// authorize starts a request at the consent page and answers its id.
func (w world) authorize(t *testing.T, scope string) uuid.UUID {
	t.Helper()
	started, err := w.s.Start(w.h.As(w.person.Token), query(w.client.Client.ID, redirect, scope))
	if err != nil {
		t.Fatal(err)
	}
	if started.Consent == nil {
		t.Fatalf("start %+v, want the consent", started)
	}
	return started.Consent.ID
}

// code approves the request and answers the code the browser takes back
// to the client.
func (w world) code(t *testing.T, id uuid.UUID, a oauth.Approval) string {
	t.Helper()
	switch {
	case a.ServiceAccountID != nil || a.NewServiceAccount != "":
	case a.Channels != nil:
		// Only an account that exists can be limited to channels it reads.
		u, err := w.h.ServiceAccounts.CreateServiceAccount(w.h.As(w.person.Token), serviceaccounts.NewServiceAccount{DisplayName: "Tool", Personal: new(true)})
		if err != nil {
			t.Fatal(err)
		}
		a.ServiceAccountID = &u.ID
	default:
		a.NewServiceAccount = "Tool"
	}
	to, err := w.s.Approve(w.h.As(w.person.Token), id, a)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(to)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "tool.example.org" || q.Get("state") != "st" || q.Get("iss") != w.s.Issuer() || q.Get("code") == "" {
		t.Fatalf("approve sends the browser to %s", to)
	}
	return q.Get("code")
}

func (w world) exchange(code string) (server.Tokens, error) {
	return w.s.Server().Exchange(context.Background(), server.TokenRequest{
		GrantType: "authorization_code", Code: code, CodeVerifier: verifier, ClientID: w.client.Client.ID, RedirectURI: redirect,
	})
}

func (w world) refresh(token string) (server.Tokens, error) {
	return w.s.Server().Exchange(context.Background(), server.TokenRequest{
		GrantType: "refresh_token", RefreshToken: token, ClientID: w.client.Client.ID,
	})
}

// connect runs the whole flow with a and answers the first tokens.
func (w world) connect(t *testing.T, a oauth.Approval) server.Tokens {
	t.Helper()
	if a.Scopes == nil {
		a.Scopes = []string{identity.ScopeIdentityRead}
	}
	tokens, err := w.exchange(w.code(t, w.authorize(t, ""), a))
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

// grant is the tool's caller under handle (empty for none).
func (w world) grant(t *testing.T, tokens server.Tokens, handle string) (identity.Principal, error) {
	t.Helper()
	return w.h.Service.AuthenticateGrant(context.Background(), tokens.AccessToken, handle)
}

func (w world) setWorkspace(t *testing.T, change func(*identity.Workspace)) {
	t.Helper()
	ws, err := w.h.Store.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	change(&ws)
	if err := w.h.Store.UpdateWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
}

func invalidGrant(err error) bool {
	e, ok := errors.AsType[*server.Error](err)
	return ok && e.Code == server.CodeInvalidGrant
}

func TestAConnectedToolActsAsTheirOwnServiceAccountOnly(t *testing.T) {
	w := newWorld(t)
	tokens := w.connect(t, oauth.Approval{})
	p, err := w.grant(t, tokens, "")
	if err != nil {
		t.Fatal(err)
	}
	account, err := w.h.Store.UserByID(context.Background(), p.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if p.UserID == w.person.User.ID || account.OwnerID == nil || *account.OwnerID != w.person.User.ID {
		t.Errorf("the tool acts as %s owned by %v, want a service account of %s", p.UserID, account.OwnerID, w.person.User.ID)
	}
	if !p.ViaGrant() || len(p.Scopes) != 1 || p.Scopes[0] != identity.ScopeIdentityRead || p.Reading != nil {
		t.Errorf("principal %+v, want the grant with identity:read alone, reading for nobody", p)
	}
	if _, err := w.h.Service.AuthenticateKey(context.Background(), tokens.AccessToken); err == nil {
		t.Error("an access token works as an API key")
	}
	w.h.Advance(identity.AccessTokenLifetime)
	if _, err := w.grant(t, tokens, ""); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("an access token of an hour ago: %v, want ErrUnauthenticated", err)
	}
}

// A code waits a minute for its exchange, not the ten a request waits
// for consent.
func TestACodeLastsAMinute(t *testing.T) {
	w := newWorld(t)
	code := w.code(t, w.authorize(t, ""), oauth.Approval{Scopes: []string{identity.ScopeIdentityRead}})
	w.h.Advance(oauth.CodeLifetime)
	if _, err := w.exchange(code); !invalidGrant(err) {
		t.Errorf("a code after a minute: %v, want invalid_grant", err)
	}
	code = w.code(t, w.authorize(t, ""), oauth.Approval{Scopes: []string{identity.ScopeIdentityRead}})
	w.h.Advance(oauth.CodeLifetime - time.Second)
	if _, err := w.exchange(code); err != nil {
		t.Errorf("a code within its minute: %v", err)
	}
}

func TestACodeUsedTwiceEndsTheGrant(t *testing.T) {
	w := newWorld(t)
	code := w.code(t, w.authorize(t, ""), oauth.Approval{Scopes: []string{identity.ScopeIdentityRead}})
	tokens, err := w.exchange(code)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.exchange(code); !invalidGrant(err) {
		t.Errorf("a code again: %v, want invalid_grant", err)
	}
	if _, err := w.grant(t, tokens, ""); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("the grant after its code came twice: %v, want ended", err)
	}
}

func TestARefreshRetriedWithinAMinuteGetsTheSameAnswerAndLaterEndsTheGrant(t *testing.T) {
	w := newWorld(t)
	first := w.connect(t, oauth.Approval{})
	second, err := w.refresh(first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.refresh(first.RefreshToken)
	if err != nil || again.RefreshToken != second.RefreshToken {
		t.Fatalf("a retry within the minute: %v, want the same answer", err)
	}
	w.h.Advance(2 * time.Minute)
	if _, err := w.refresh(first.RefreshToken); !invalidGrant(err) {
		t.Errorf("the old refresh token after the minute: %v, want invalid_grant", err)
	}
	if _, err := w.grant(t, second, ""); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("an access token after a reuse: %v, want ended", err)
	}
}

func TestRefreshingNeverMovesTheGrantsEnd(t *testing.T) {
	w := newWorld(t)
	end := w.h.Now.Add(2 * time.Hour)
	tokens := w.connect(t, oauth.Approval{ExpiresAt: &end})
	w.h.Advance(90 * time.Minute)
	tokens, err := w.refresh(tokens.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if !tokens.AccessUntil.Equal(end) {
		t.Errorf("an access token until %v, want the grant's end %v", tokens.AccessUntil, end)
	}
	w.h.Advance(30 * time.Minute)
	if _, err := w.refresh(tokens.RefreshToken); !invalidGrant(err) {
		t.Errorf("a refresh after the grant's end: %v, want invalid_grant", err)
	}
}

func TestConsentNeverGrantsAdminScopesOrWhatWasNotAsked(t *testing.T) {
	w := newWorld(t)
	for _, scopes := range [][]string{{identity.ScopeIdentityAdminRead}, {identity.ScopeIdentityWrite}, {identity.ScopeScimRead}} {
		id := w.authorize(t, identity.ScopeIdentityRead+" "+identity.ScopeIdentityAdminRead)
		_, err := w.s.Approve(w.h.As(w.person.Token), id, oauth.Approval{NewServiceAccount: "Tool", Scopes: scopes})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("approving %v: %v, want ErrInvalidInput", scopes, err)
		}
	}
	consent, err := w.s.Request(w.h.As(w.person.Token), w.authorize(t, identity.ScopeIdentityRead+" "+identity.ScopeIdentityAdminRead))
	if err != nil {
		t.Fatal(err)
	}
	if len(consent.Scopes) != 1 || len(consent.Refused) != 1 || consent.Refused[0] != identity.ScopeIdentityAdminRead {
		t.Errorf("consent shows %v and refuses %v", consent.Scopes, consent.Refused)
	}
}

func TestConsentShowsTheProvenHostAndWarnsOfADynamicClient(t *testing.T) {
	w := newWorld(t)
	consent, err := w.s.Request(w.h.As(w.person.Token), w.authorize(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	if consent.Client.ProvenHost != "tool.example.org" || consent.Client.Confirmed || consent.Client.Source != identity.OAuthSourceDynamic {
		t.Errorf("consent shows %+v, want tool.example.org, unconfirmed, dynamic", consent.Client)
	}
}

func TestStartNeverSendsTheBrowserToAnUnlistedRedirect(t *testing.T) {
	w := newWorld(t)
	started, err := w.s.Start(w.h.As(w.person.Token), query(w.client.Client.ID, "https://evil.example/back", ""))
	if err != nil || started.Refused != string(server.UntrustedRedirect) || started.RedirectTo != "" {
		t.Errorf("an unlisted redirect URI: %+v %v, want refused for its redirect", started, err)
	}
	q, err := url.ParseQuery(query(w.client.Client.ID, redirect, ""))
	if err != nil {
		t.Fatal(err)
	}
	q.Set("code_challenge_method", "plain")
	started, err = w.s.Start(w.h.As(w.person.Token), q.Encode())
	if err != nil || started.RedirectTo == "" {
		t.Errorf("a request without S256: %+v %v, want the client's redirect URI with an error", started, err)
	}
}

func TestConsentNeedsARecentSignIn(t *testing.T) {
	w := newWorld(t)
	id := w.authorize(t, "")
	w.h.Advance(time.Hour)
	_, err := w.s.Approve(w.h.As(w.person.Token), id, oauth.Approval{NewServiceAccount: "Tool", Scopes: []string{identity.ScopeIdentityRead}})
	if err == nil {
		t.Error("a session of an hour ago consents")
	}
}

func TestTheConsentAuditNamesTheHostNeverTheName(t *testing.T) {
	log := &audittest.Recorder{}
	w := newWorld(t, identity.WithAudit(log))
	w.connect(t, oauth.Approval{})
	for _, e := range log.Entries() {
		if e.Action != audit.OAuthConsented {
			continue
		}
		if _, ok := e.Details["clientName"]; ok || e.Details["provenHost"] != "tool.example.org" {
			t.Errorf("consent audited %v, want the proven host and no client name", e.Details)
		}
		return
	}
	t.Errorf("audit %v, want the consent", log.Actions())
}

func TestTheClientRevokingItsGrantStopsItsTokens(t *testing.T) {
	w := newWorld(t)
	tokens := w.connect(t, oauth.Approval{})
	if err := w.s.Server().Revoke(context.Background(), tokens.RefreshToken, w.client.Client.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.grant(t, tokens, ""); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("an access token after the client revoked its grant: %v, want ended", err)
	}
}

// A grant's tokens are only for /api/v1/mcp (RFC 8707): no realtime
// connection stands on a grant, so none outlives its client's refusal.
func TestNoRealtimeConnectionStandsOnAGrant(t *testing.T) {
	w := newWorld(t)
	p, err := w.grant(t, w.connect(t, oauth.Approval{}), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.h.Service.Admit(context.Background(), p.UserID, p.KeyID, uuid.UUID{}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("a connection on a grant: %v, want ErrUnauthenticated", err)
	}
}

func TestTheWorkspaceClosesTheFlow(t *testing.T) {
	w := newWorld(t)
	tokens := w.connect(t, oauth.Approval{})
	w.setWorkspace(t, func(ws *identity.Workspace) { ws.MCPOAuth = identity.MCPOAuthOff })
	if _, err := w.grant(t, tokens, ""); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("a token while mcpOAuth is off: %v, want ErrUnauthenticated", err)
	}
	if _, err := w.s.Server().Register(context.Background(), server.ClientMetadata{RedirectURIs: []string{redirect}}); err == nil {
		t.Error("a client registers while mcpOAuth is off")
	}
	if _, err := w.s.ServerMetadata(context.Background()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the metadata while mcpOAuth is off: %v, want ErrNotFound", err)
	}
}

func TestHostsModeLetsOnlyClientsRegisteredInAdvanceSignIn(t *testing.T) {
	w := newWorld(t)
	w.setWorkspace(t, func(ws *identity.Workspace) { ws.MCPOAuth = identity.MCPOAuthHosts })
	started, err := w.s.Start(w.h.As(w.person.Token), query(w.client.Client.ID, redirect, ""))
	if err != nil || started.Refused != string(server.UntrustedClosed) {
		t.Errorf("a dynamic client under hosts: %+v %v, want refused as closed", started, err)
	}
	admin := w.h.Admin()
	reg, err := w.s.RegisterClient(w.h.As(admin.Token), oauth.NewClient{Name: "Desk", RedirectURIs: []string{redirect}})
	if err != nil {
		t.Fatal(err)
	}
	started, err = w.s.Start(w.h.As(w.person.Token), query(reg.Client.ID, redirect, ""))
	if err != nil || started.Consent == nil || !started.Consent.Client.Confirmed {
		t.Errorf("a client registered in advance under hosts: %+v %v, want a confirmed consent", started, err)
	}
}

func TestOnlyAnAdminsFreshSessionRegistersAClientAndEveryAdminLearnsOfIt(t *testing.T) {
	log := &audittest.Recorder{}
	w := newWorld(t, identity.WithAudit(log))
	if _, err := w.s.RegisterClient(w.h.As(w.person.Token), oauth.NewClient{Name: "Desk", RedirectURIs: []string{redirect}}); err == nil {
		t.Error("a member registers a client in advance")
	}
	admin := w.h.Admin()
	reg, err := w.s.RegisterClient(w.h.As(admin.Token), oauth.NewClient{Name: "Desk", RedirectURIs: []string{redirect}, Confidential: true})
	if err != nil {
		t.Fatal(err)
	}
	if reg.Secret == "" || reg.Client.Source != identity.OAuthSourceRegistered {
		t.Errorf("registered %+v, want a confidential client registered in advance", reg)
	}
	if !slices.Contains(log.Actions(), audit.OAuthClientRegistered) {
		t.Errorf("audit %v, want the registration", log.Actions())
	}
	mailed := slices.ContainsFunc(w.h.Store.Notices(admin.User.ID), func(n identity.Notice) bool {
		return n.Kind == identity.NoticeOAuthClientRegistered
	})
	if !mailed {
		t.Error("the admin is not mailed about the registration")
	}
	renamed := "Desk 2"
	if _, err := w.s.ChangeClient(w.h.As(admin.Token), reg.Client.ID, oauth.ClientChange{Name: &renamed}); err != nil {
		t.Fatal(err)
	}
	changed := slices.ContainsFunc(w.h.Store.Notices(admin.User.ID), func(n identity.Notice) bool {
		return n.Kind == identity.NoticeOAuthClientChanged && n.Name == renamed
	})
	if !changed || !slices.Contains(log.Actions(), audit.OAuthClientChanged) {
		t.Errorf("a changed client: mailed %v, audit %v, want both", changed, log.Actions())
	}
	w.h.Advance(time.Hour)
	if _, err := w.s.RegisterClient(w.h.As(admin.Token), oauth.NewClient{Name: "Late", RedirectURIs: []string{redirect}}); err == nil {
		t.Error("an admin's session of an hour ago registers a client")
	}
}

func TestDeletingARegisteredClientEndsItsGrants(t *testing.T) {
	w := newWorld(t)
	admin := w.h.Admin()
	reg, err := w.s.RegisterClient(w.h.As(admin.Token), oauth.NewClient{Name: "Desk", RedirectURIs: []string{redirect}})
	if err != nil {
		t.Fatal(err)
	}
	w.client = server.Registration{Client: server.Client{ID: reg.Client.ID}}
	tokens := w.connect(t, oauth.Approval{})
	if err := w.s.DeleteClient(w.h.As(admin.Token), reg.Client.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.grant(t, tokens, ""); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("a token of a deleted client: %v, want ended", err)
	}
	if _, err := w.refresh(tokens.RefreshToken); err == nil {
		t.Error("a deleted client refreshes")
	}
}

func TestAnUnclaimedClientIsSweptAfterADay(t *testing.T) {
	w := newWorld(t)
	w.h.Advance(server.DefaultUnclaimedLifetime)
	swept, err := w.s.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if swept != 1 {
		t.Errorf("swept %d clients, want the unclaimed one", swept)
	}
	if _, err := w.h.Store.OAuthClientByID(context.Background(), w.client.Client.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the client after the sweep: %v, want ErrNotFound", err)
	}
}

func TestTheToolReadsForItsOwnerOnlyWithTheHandleTheOwnerGranted(t *testing.T) {
	w := newWorld(t)
	tokens := w.connect(t, oauth.Approval{})
	p, err := w.grant(t, tokens, "")
	if err != nil {
		t.Fatal(err)
	}
	asked, err := w.s.RequestOwnerAccess(identity.WithPrincipal(context.Background(), p), oauth.OwnerAccessRequest{
		Scopes: []string{identity.ScopeIdentityRead}, Reason: "summarize what you missed",
	})
	if err != nil {
		t.Fatal(err)
	}
	handle := asked.ID.String()
	if _, err := w.grant(t, tokens, handle); !errors.Is(err, identity.ErrOwnerHandle) {
		t.Fatalf("the handle before the owner decided: %v, want ErrOwnerHandle", err)
	}
	if _, err := w.s.Decide(w.h.As(w.person.Token), asked.ID, oauth.DecideRequest); err != nil {
		t.Fatal(err)
	}
	if p, _ = w.grant(t, tokens, ""); p.Reading != nil {
		t.Error("the tool reads for its owner without the handle")
	}
	p, err = w.grant(t, tokens, handle)
	if err != nil {
		t.Fatal(err)
	}
	if p.Reading == nil || p.Reading.Owner != w.person.User.ID || p.Reading.Handle != asked.ID {
		t.Fatalf("with the handle: %+v, want reading for the owner under it", p.Reading)
	}
	owner, ok := p.AsOwner(identity.ScopeIdentityRead)
	if !ok || owner.UserID != w.person.User.ID || owner.ReadsFor != p.UserID || owner.Handle != asked.ID {
		t.Errorf("as owner: %+v %v", owner, ok)
	}
	if _, ok := p.AsOwner(identity.ScopeIdentityWrite); ok {
		t.Error("the tool writes as its owner")
	}
	if _, err := w.grant(t, tokens, uuid.New().String()); !errors.Is(err, identity.ErrOwnerHandle) {
		t.Errorf("an unknown handle: %v, want ErrOwnerHandle", err)
	}
	w.h.Advance(oauth.OwnerRequestReading)
	refreshed, err := w.refresh(tokens.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.grant(t, refreshed, handle); !errors.Is(err, identity.ErrOwnerHandle) {
		t.Errorf("a handle for one request after its hour: %v, want ErrOwnerHandle", err)
	}
}

func TestOnlyAGrantAsksForItsOwnersReading(t *testing.T) {
	w := newWorld(t)
	_, err := w.s.RequestOwnerAccess(w.h.As(w.person.Token), oauth.OwnerAccessRequest{Scopes: []string{identity.ScopeIdentityRead}})
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a person asks for owner reading: %v, want ErrForbidden", err)
	}
}

func TestDisablingThePersonEndsTheirToolsGrantsAndSaysWhy(t *testing.T) {
	log := &audittest.Recorder{}
	w := newWorld(t, identity.WithAudit(log))
	tokens := w.connect(t, oauth.Approval{})
	if _, err := w.h.Accounts.DisableUser(w.h.As(w.h.Admin().Token), w.person.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.grant(t, tokens, ""); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("a token after its owner was disabled: %v, want ended", err)
	}
	found := false
	for _, e := range log.Entries() {
		found = found || e.Action == audit.OAuthGrantEnded && e.Details["by"] == "account_disabled"
	}
	if !found {
		t.Errorf("audit %v, want the grant ended by account_disabled", log.Actions())
	}
}

// mention is a message of author to the tool: the tool's caller, the
// channel, and the message's id, its handle.
func (w world) mention(t *testing.T, tokens server.Tokens, author uuid.UUID) (identity.Principal, uuid.UUID, uuid.UUID) {
	t.Helper()
	p, err := w.grant(t, tokens, "")
	if err != nil {
		t.Fatal(err)
	}
	channel, message := uuid.New(), uuid.New()
	if err := w.s.Mentioned(context.Background(), author, p.UserID, channel, message); err != nil {
		t.Fatal(err)
	}
	return p, channel, message
}

func (w world) askWith(p identity.Principal, message uuid.UUID) (oauth.OwnerAccessView, error) {
	return w.s.RequestOwnerAccess(identity.WithPrincipal(context.Background(), p), oauth.OwnerAccessRequest{
		Scopes: []string{identity.ScopeIdentityRead}, Reason: "answer your question", MessageID: &message,
	})
}

func TestTheOwnersMessageIsTheirYesOnlyWhenTheyChoseSo(t *testing.T) {
	w := newWorld(t)
	tokens := w.connect(t, oauth.Approval{})
	p, _, message := w.mention(t, tokens, w.person.User.ID)
	if _, err := w.grant(t, tokens, message.String()); !errors.Is(err, identity.ErrOwnerHandle) {
		t.Fatalf("a message's handle before the tool asked: %v, want ErrOwnerHandle", err)
	}
	asked, err := w.askWith(p, message)
	if err != nil {
		t.Fatal(err)
	}
	if asked.State != identity.OwnerAccessWaiting {
		t.Errorf("asking with the message without the owner's opt-in: %s, want waiting", asked.State)
	}
	if _, err := w.grant(t, tokens, message.String()); !errors.Is(err, identity.ErrOwnerHandle) {
		t.Errorf("a waiting message's handle: %v, want ErrOwnerHandle", err)
	}
}

func TestWithTheOptInTheOwnersMessageLetsTheToolReadUntilItAnswers(t *testing.T) {
	w := newWorld(t)
	tokens := w.connect(t, oauth.Approval{MessageIsYes: new(true)})
	p, _, teammates := w.mention(t, tokens, uuid.New())
	if _, err := w.askWith(p, teammates); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("asking with a teammate's message: %v, want ErrInvalidInput", err)
	}
	p, channel, message := w.mention(t, tokens, w.person.User.ID)
	asked, err := w.askWith(p, message)
	if err != nil {
		t.Fatal(err)
	}
	if asked.State != identity.OwnerAccessGranted || asked.Until == nil || !asked.Until.Equal(w.h.Now.Add(oauth.MentionReading)) {
		t.Errorf("asking with the owner's message and the opt-in: %s until %v, want granted for 15 minutes", asked.State, asked.Until)
	}
	if p, err = w.grant(t, tokens, message.String()); err != nil || p.Reading == nil || p.Reading.Owner != w.person.User.ID {
		t.Fatalf("with the message's handle: %+v %v, want reading for the owner", p.Reading, err)
	}
	if err := w.s.Answered(context.Background(), p.UserID, channel); err != nil {
		t.Fatal(err)
	}
	if _, err := w.grant(t, tokens, message.String()); !errors.Is(err, identity.ErrOwnerHandle) {
		t.Errorf("the handle after the tool answered: %v, want ErrOwnerHandle", err)
	}
}

func TestARequestConsentsOnlyForThePersonWhoStartedIt(t *testing.T) {
	w := newWorld(t)
	id := w.authorize(t, "")
	other := w.h.Admin()
	if _, err := w.s.Request(w.h.As(other.Token), id); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("another person reads the request: %v, want ErrNotFound", err)
	}
	_, err := w.s.Approve(w.h.As(other.Token), id, oauth.Approval{NewServiceAccount: "Tool", Scopes: []string{identity.ScopeIdentityRead}})
	if !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("another person approves the request: %v, want ErrNotFound", err)
	}
	if _, err := w.s.Refuse(w.h.As(other.Token), id); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("another person refuses the request: %v, want ErrNotFound", err)
	}
	if _, err := w.s.Request(w.h.As(w.person.Token), id); err != nil {
		t.Errorf("the person who started it: %v", err)
	}
}

// everyoneReads is a fake of identity.Channels in which everyone,
// connected tools' new accounts included, reads its channels.
type everyoneReads []uuid.UUID

func (r everyoneReads) CanRead(_ context.Context, _, channelID uuid.UUID) (bool, error) {
	return slices.Contains(r, channelID), nil
}

func (r everyoneReads) Invitable(ctx context.Context, userID, channelID uuid.UUID) (bool, error) {
	return r.CanRead(ctx, userID, channelID)
}

func (everyoneReads) CoMembers(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return []uuid.UUID{userID}, nil
}

// A grant limited to channels lends its owner's reading only there: a
// request for another channel is refused, and a yes whose channels the
// grant does not reach reads nothing, never everywhere.
func TestOwnerReadingNeverPassesTheGrantsChannels(t *testing.T) {
	a, b := uuid.NewV7(), uuid.NewV7()
	w := newWorld(t, identity.WithChannels(everyoneReads{a, b}))
	tokens := w.connect(t, oauth.Approval{Channels: []uuid.UUID{b}})
	p, err := w.grant(t, tokens, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.s.RequestOwnerAccess(identity.WithPrincipal(context.Background(), p), oauth.OwnerAccessRequest{
		Scopes: []string{identity.ScopeIdentityRead}, Channels: []uuid.UUID{a}, Reason: "summarize a",
	})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("asking for a channel outside the grant: %v, want ErrInvalidInput", err)
	}
	until := w.h.Now.Add(time.Hour)
	granted := identity.OwnerAccess{
		ID: uuid.NewV7(), KeyID: p.KeyID, OwnerID: w.person.User.ID, Kind: identity.OwnerAccessAsked,
		Scopes: []string{identity.ScopeIdentityRead}, Channels: []uuid.UUID{a}, State: identity.OwnerAccessGranted,
		CreatedAt: w.h.Now, DecidedAt: &w.h.Now, Until: &until,
	}
	if err := w.h.Store.InsertOwnerAccess(context.Background(), granted); err != nil {
		t.Fatal(err)
	}
	if got, err := w.grant(t, tokens, granted.ID.String()); !errors.Is(err, identity.ErrOwnerHandle) {
		t.Errorf("a yes for channels outside the grant: %+v %v, want ErrOwnerHandle", got.Reading, err)
	}
	asked, err := w.s.RequestOwnerAccess(identity.WithPrincipal(context.Background(), p), oauth.OwnerAccessRequest{
		Scopes: []string{identity.ScopeIdentityRead}, Reason: "summarize what I can",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Decide(w.h.As(w.person.Token), asked.ID, oauth.DecideRequest); err != nil {
		t.Fatal(err)
	}
	got, err := w.grant(t, tokens, asked.ID.String())
	if err != nil || got.Reading == nil || !slices.Equal(got.Reading.Channels, []uuid.UUID{b}) {
		t.Errorf("a yes for every channel: %+v %v, want only the grant's channel %s", got.Reading, err, b)
	}
}
