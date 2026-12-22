// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package saml

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	samlcache "github.com/bds421/rho-kit/auth/saml/v2/cache"
	"github.com/bds421/rho-kit/auth/saml/v2/samltest"
	sharedcache "github.com/bds421/rho-kit/data/v2/cache"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/guests"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
)

// exchange is the browser's side of one step, as httpapi's is.
type exchange struct {
	w *httptest.ResponseRecorder
	r *http.Request
}

func (e exchange) ResponseWriter() http.ResponseWriter { return e.w }
func (e exchange) Request() *http.Request              { return e.r }

// The identity provider is made once: RSA key generation is most of a
// test's time.
var idp struct {
	once sync.Once
	idp  *samltest.IdP
}

// harness is identity's core with single sign-on through this package's
// flow, and a SAML provider at a local identity provider.
type harness struct {
	*identitytest.Stack
	signOns  *signon.Service
	idp      *samltest.IdP
	admin    context.Context
	provider signon.SignOnProvider
	// answer changes the next answer before it is sent.
	answer func(a *samltest.Answer)
	// requested is the last request the identity provider read.
	requested samltest.Request
	// metadata is what the metadata URL serves.
	metadata []byte
	log      *audittest.Recorder
	// readable is the channels each account reads, for guests' terms.
	readable identitytest.Readable
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	mc := sharedcache.MustNewMemoryCache()
	t.Cleanup(func() { _ = mc.Close() })
	store := samlcache.New(mc, "saml:")
	flow := New(store, store)
	flow.keyBits = 2048
	log := &audittest.Recorder{}
	readable := identitytest.Readable{}
	stack := identitytest.NewStack(t, identity.WithAudit(log), identity.WithChannels(readable))
	idp.once.Do(func() { idp.idp = samltest.NewIdP(t) })
	h := &harness{Stack: stack, idp: idp.idp, log: log, readable: readable}
	fetch := func(_ context.Context, raw string) ([]byte, error) {
		if raw != "https://idp.example.com/metadata" {
			return nil, errors.New("unknown URL")
		}
		return h.metadata, nil
	}
	h.signOns = signon.New(stack.Service, stack.Store,
		signon.WithFlow(&signontest.SignOnFlow{}, signontest.Secrets{}), signon.WithSAML(flow, fetch, nil))
	h.admin = h.As(h.Admin().Token)
	h.provider = h.add(h.idp, "Example IdP")
	return h
}

// add makes a saml provider for idp in its two steps: first without the
// identity provider, which then gets the entity ID, then with its
// metadata.
func (h *harness) add(idp *samltest.IdP, name string) signon.SignOnProvider {
	h.T.Helper()
	p, err := h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{Kind: new(signon.KindSAML), Name: new(name), VerifiesAddresses: new(true)})
	if err != nil {
		h.T.Fatal(err)
	}
	if p.Enabled() || p.Issuer != "" {
		h.T.Fatalf("a provider without its identity provider is enabled: %+v", p)
	}
	if p, err = h.signOns.UpdateSignOnProvider(h.admin, p.ID, signon.SignOnProviderChange{IdPMetadata: new(string(idp.Metadata()))}); err != nil {
		h.T.Fatal(err)
	}
	return p
}

// signOn runs a sign-on from start to the ACS, start being StartSignOn or
// StartSignOnLink.
func (h *harness) signOn(start func(signon.Browser) (string, error)) (signon.SignOnOutcome, error) {
	h.T.Helper()
	return h.signOnAt(h.idp, h.provider, h.provider.ID, start)
}

// signOnAt is signOn at the identity provider idp for provider, posting
// the answer to the ACS of acs.
func (h *harness) signOnAt(
	idp *samltest.IdP, provider signon.SignOnProvider, acs uuid.UUID, start func(signon.Browser) (string, error),
) (signon.SignOnOutcome, error) {
	h.T.Helper()
	rec := httptest.NewRecorder()
	opening := httptest.NewRequestWithContext(h.T.Context(), http.MethodPost, "https://chat.example/api/v1/sign-on/providers/x/start", nil)
	target, err := start(exchange{w: rec, r: opening})
	if err != nil {
		return signon.SignOnOutcome{}, err
	}
	spCert, err := x509.ParseCertificate(provider.SAML.Certificate)
	if err != nil {
		h.T.Fatal(err)
	}
	req, err := idp.ReadRequest(target, spCert)
	if err != nil {
		h.T.Fatal(err)
	}
	h.requested = req
	a := idp.Answer(req, provider.ClientID, time.Now())
	a.Attributes = map[string][]string{
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress": {"carol@example.org"},
		"http://schemas.microsoft.com/identity/claims/displayname":           {"Carol"},
	}
	if h.answer != nil {
		h.answer(&a)
	}
	form := url.Values{"SAMLResponse": {idp.Response(h.T, a)}, "RelayState": {req.RelayState}}
	post := httptest.NewRequestWithContext(h.T.Context(), http.MethodPost, req.ACSURL, strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range rec.Result().Cookies() {
		post.AddCookie(c)
	}
	return h.signOns.FinishSAMLSignOn(context.Background(), exchange{w: httptest.NewRecorder(), r: post}, acs, "Firefox")
}

func (h *harness) signIn(start signon.SignOnStart) (signon.SignOnOutcome, error) {
	return h.signOn(func(b signon.Browser) (string, error) {
		return h.signOns.StartSignOn(context.Background(), b, h.provider.ID, start)
	})
}

func TestTheProviderTakesItsIdentityProviderFromTheMetadata(t *testing.T) {
	h := newHarness(t)
	p := h.provider
	if p.Issuer != h.idp.EntityID || p.SAML.SSOURL != h.idp.SSOURL || len(p.SAML.Certificates) != 1 ||
		p.ClientID != "https://chat.example/api/v1/sign-on/providers/"+p.ID.String()+"/saml/metadata" {
		t.Fatalf("provider %+v, saml %+v", p, p.SAML)
	}
	if len(p.SAML.SealedKey) == 0 || len(p.SAML.Certificate) == 0 {
		t.Fatal("no service provider key")
	}
	md, err := h.signOns.SAMLServiceMetadata(context.Background(), p.ID)
	if err != nil || !strings.Contains(string(md), p.ClientID) || !strings.Contains(string(md), h.signOns.SAMLACSURL(p.ID)) {
		t.Fatalf("metadata %s, %v", md, err)
	}
}

func TestSignInInvitationAndLinkAgainstAnIdentityProvider(t *testing.T) {
	h := newHarness(t)
	if _, err := h.signOns.UpdateSignOnProvider(h.admin, h.provider.ID, signon.SignOnProviderChange{SignUpDomains: &[]string{"example.org"}}); err != nil {
		t.Fatal(err)
	}
	out, err := h.signIn(signon.SignOnStart{})
	if err != nil || out.SignedIn == nil || out.SignedIn.User.Email != "carol@example.org" || out.SignedIn.User.DisplayName != "Carol" {
		t.Fatalf("sign-up: %+v, %v", out, err)
	}
	again, err := h.signIn(signon.SignOnStart{})
	if err != nil || again.SignedIn.User.ID != out.SignedIn.User.ID {
		t.Fatalf("sign-in through the link: %+v, %v", again, err)
	}

	issued, err := h.Invitations.Invite(h.admin, "dave@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	h.answer = func(a *samltest.Answer) { a.NameID = "dave" }
	invited, err := h.signIn(signon.SignOnStart{InviteToken: h.Token(issued.Link)})
	if err != nil || invited.SignedIn.User.Email != "dave@example.org" {
		t.Fatalf("invitation: %+v, %v", invited, err)
	}

	bob := h.Member()
	h.answer = func(a *samltest.Answer) { a.NameID = "bob" }
	linked, err := h.signOn(func(b signon.Browser) (string, error) {
		return h.signOns.StartSignOnLink(h.As(bob.Token), b, h.provider.ID)
	})
	if err != nil || !linked.Linked {
		t.Fatalf("link: %+v, %v", linked, err)
	}
	links, err := h.signOns.SignOnLinks(h.As(bob.Token))
	if err != nil || len(links) != 1 || links[0].Issuer != h.idp.EntityID {
		t.Fatalf("bob's links %+v, %v", links, err)
	}
}

func TestAddressesCountOnlyOnTheAdminsWord(t *testing.T) {
	h := newHarness(t)
	if _, err := h.signOns.UpdateSignOnProvider(h.admin, h.provider.ID, signon.SignOnProviderChange{
		SignUpDomains: &[]string{"example.org"}, VerifiesAddresses: new(false),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.signIn(signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnUnverified) {
		t.Fatalf("an unverified address signed up: %v", err)
	}
}

func TestAWrongAnswerIsRefused(t *testing.T) {
	h := newHarness(t)
	h.answer = func(a *samltest.Answer) { a.Audience = "https://other.example" }
	if _, err := h.signIn(signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnFailed) {
		t.Fatalf("an answer for another audience: %v", err)
	}
}

func TestTheEntityIDStays(t *testing.T) {
	h := newHarness(t)
	other := *h.idp
	other.EntityID = "urn:example:other"
	_, err := h.signOns.UpdateSignOnProvider(h.admin, h.provider.ID, signon.SignOnProviderChange{IdPMetadata: new(string(other.Metadata()))})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("the entity ID changed: %v", err)
	}
}

func TestNoLogoutAndNoForeignKey(t *testing.T) {
	f := &Flow{}
	if err := f.VerifyLogout(context.Background(), signon.SignOnClient{}, "", nil); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("logout: %v", err)
	}
	if _, err := config(signon.SignOnClient{}); err == nil {
		t.Fatal("a client without SAML was configured")
	}
	if got := attribute(map[string][]string{"urn:oid:name": {"x"}, "mail": {"y"}}, nameAttributes); got != "x" {
		t.Fatalf("attribute %q", got)
	}
}

func TestMetadataIsFetchedAndRefreshed(t *testing.T) {
	h := newHarness(t)
	h.metadata = h.idp.Metadata()
	p, err := h.signOns.UpdateSignOnProvider(h.admin, h.provider.ID, signon.SignOnProviderChange{IdPMetadataURL: new("https://idp.example.com/metadata")})
	if err != nil || p.SAML.MetadataURL != "https://idp.example.com/metadata" {
		t.Fatalf("metadata URL: %+v, %v", p.SAML, err)
	}
	rotated := *h.idp
	rotated.SSOURL = "https://idp.example.com/sso2"
	h.metadata = rotated.Metadata()
	if err := h.signOns.RefreshSAMLMetadata(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := h.Store.SignOnProvider(context.Background(), h.provider.ID)
	if err != nil || got.SAML.SSOURL != "https://idp.example.com/sso2" {
		t.Fatalf("after the refresh %+v, %v", got.SAML, err)
	}
	foreign := *h.idp
	foreign.EntityID = "urn:example:other"
	h.metadata = foreign.Metadata()
	if err := h.signOns.RefreshSAMLMetadata(context.Background()); err == nil {
		t.Fatal("metadata of another entity ID was taken")
	}
	entries := h.log.Entries()
	last := entries[len(entries)-1]
	if last.Action != audit.SignOnProviderUpdated || last.Outcome != audit.OutcomeFailure || last.Details["reason"] != "entity-id-changed" {
		t.Fatalf("the refusal was not audited: %+v", last)
	}
	if got, _ := h.Store.SignOnProvider(context.Background(), h.provider.ID); got.Issuer != h.idp.EntityID {
		t.Fatalf("the issuer changed to %q", got.Issuer)
	}
}

func TestASAMLLinkIsAWayInAndHasNoLogout(t *testing.T) {
	h := newHarness(t)
	if _, err := h.signOns.UpdateSignOnProvider(h.admin, h.provider.ID, signon.SignOnProviderChange{SignUpDomains: &[]string{"example.org"}}); err != nil {
		t.Fatal(err)
	}
	out, err := h.signIn(signon.SignOnStart{})
	if err != nil {
		t.Fatal(err)
	}
	carol := h.As(out.SignedIn.Token)
	links, _ := h.signOns.SignOnLinks(carol)
	if err := h.signOns.Unlink(carol, links[0].ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the only way in, a SAML link, was removed: %v", err)
	}
	if err := h.signOns.LogoutByProvider(context.Background(), h.provider.ID, "token"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("a SAML provider took a back-channel logout: %v", err)
	}
}

func TestASAMLProviderHasNoClientOfItsOwn(t *testing.T) {
	h := newHarness(t)
	_, err := h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{Kind: new(signon.KindSAML), Name: new("Other"), ClientSecret: new("x")})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("a client secret: %v", err)
	}
	// The identity provider cannot know the entity ID before the provider exists.
	_, err = h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{
		Kind: new(signon.KindSAML), Name: new("Other"), IdPMetadata: new(string(h.idp.Metadata())),
	})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("metadata at the first step: %v", err)
	}
}

func TestAProviderWaitingForItsMetadataSignsNobodyIn(t *testing.T) {
	h := newHarness(t)
	p, err := h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{Kind: new(signon.KindSAML), Name: new("Waiting")})
	if err != nil {
		t.Fatal(err)
	}
	md, err := h.signOns.SAMLServiceMetadata(context.Background(), p.ID)
	if err != nil || !strings.Contains(string(md), p.ClientID) || !strings.Contains(string(md), h.signOns.SAMLACSURL(p.ID)) {
		t.Fatalf("the service provider's metadata before the identity provider's: %s, %v", md, err)
	}
	// The metadata names no identity provider, only the service
	// provider's own certificate and ACS.
	if s := string(md); strings.Contains(s, "IDPSSODescriptor") || strings.Contains(s, "SingleSignOnService") ||
		strings.Count(s, "<X509Certificate") != 1 || strings.Count(s, "<AssertionConsumerService") != 1 {
		t.Fatalf("a waiting provider's metadata names more than its service provider: %s", md)
	}
	if got, _ := h.Store.SignOnProvider(context.Background(), p.ID); got.Issuer != "" || got.SAML.SSOURL != "" || len(got.SAML.Certificates) != 0 {
		t.Fatalf("a waiting provider gained an identity provider: %+v", got.SAML)
	}
	public, _ := h.signOns.PublicSignOn(context.Background())
	if len(public.Providers) != 1 || public.Providers[0].ID != h.provider.ID {
		t.Fatalf("the sign-in page offers %+v", public.Providers)
	}
	if _, err := h.signOns.StartSignOn(context.Background(), exchange{}, p.ID, signon.SignOnStart{}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("a sign-in started: %v", err)
	}
	if _, err := h.signOns.FinishSAMLSignOn(context.Background(), exchange{}, p.ID, ""); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("its ACS took an answer: %v", err)
	}
}

// A SAML entity ID may not be another protocol's issuer, nor Google's or
// Microsoft's OpenID Connect hosts; Entra's own SAML entity ID is one.
func TestAnEntityIDTakesNoOtherProvidersIssuer(t *testing.T) {
	h := newHarness(t)
	_, err := h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{
		Kind: new(signon.KindOIDC), Name: new("OIDC"), Issuer: new(h.idp.EntityID), ClientID: new("aiyori"),
	})
	if !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("an OpenID Connect issuer that is a SAML entity ID: %v", err)
	}
	oidc, err := h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{
		Kind: new(signon.KindOIDC), Name: new("OIDC"), Issuer: new("https://id.example.org"), ClientID: new("aiyori"),
	})
	if err != nil {
		t.Fatal(err)
	}
	for entityID, want := range map[string]error{
		oidc.Issuer: identity.ErrConflict, h.idp.EntityID: identity.ErrConflict, "https://accounts.google.com": identity.ErrInvalidInput,
		"https://login.microsoftonline.com/0b6f5c1e-3f0a-4a63-9a43-2f3c6d1b7e55/v2.0": identity.ErrInvalidInput,
		"https://sts.windows.net/0b6f5c1e-3f0a-4a63-9a43-2f3c6d1b7e55/":               nil,
	} {
		other := *h.idp
		other.EntityID = entityID
		p, err := h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{Kind: new(signon.KindSAML), Name: new("Other")})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.signOns.UpdateSignOnProvider(h.admin, p.ID, signon.SignOnProviderChange{IdPMetadata: new(string(other.Metadata()))}); !errors.Is(err, want) {
			t.Errorf("entity ID %s: %v, want %v", entityID, err, want)
		}
		_ = h.signOns.DeleteSignOnProvider(h.admin, p.ID)
	}
}

// Entra ID's SAML address is the user's Email, which a tenant admin sets
// to any domain: the admin's word that it verifies addresses is refused
// when its metadata comes after the word (the second step), when the word
// comes after the metadata (an update), and the provider takes the
// metadata without it, signing in only people who have a link.
func TestEntraSAMLIsNotTakenToVerifyAddresses(t *testing.T) {
	h := newHarness(t)
	entra := *h.idp
	entra.EntityID = "https://sts.windows.net/0b6f5c1e-3f0a-4a63-9a43-2f3c6d1b7e55/"
	metadata := signon.SignOnProviderChange{IdPMetadata: new(string(entra.Metadata()))}
	p, err := h.signOns.CreateSignOnProvider(h.admin, signon.SignOnProviderChange{Kind: new(signon.KindSAML), Name: new("Entra"), VerifiesAddresses: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.signOns.UpdateSignOnProvider(h.admin, p.ID, metadata)
	if !errors.Is(err, signon.ErrEntraSAMLAddresses) || !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("Entra's metadata after the word: %v", err)
	}
	taken, err := h.signOns.UpdateSignOnProvider(h.admin, p.ID, signon.SignOnProviderChange{IdPMetadata: metadata.IdPMetadata, VerifiesAddresses: new(false)})
	if err != nil || taken.Issuer != entra.EntityID || taken.VerifiesAddresses {
		t.Fatalf("Entra's metadata without the word: %+v, %v", taken, err)
	}
	_, err = h.signOns.UpdateSignOnProvider(h.admin, p.ID, signon.SignOnProviderChange{VerifiesAddresses: new(true)})
	if !errors.Is(err, signon.ErrEntraSAMLAddresses) {
		t.Fatalf("the word after Entra's metadata: %v", err)
	}
}

// Should a SAML provider share another's issuer all the same (as before
// the check, or by a row written past it), it resolves none of the other
// provider's links: a link is its own provider's.
func TestACollidingEntityIDResolvesNoOtherProvidersLink(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	oidc := signon.SignOnProvider{
		ID: uuid.New(), Name: "OIDC", Kind: signon.KindOIDC, Issuer: h.idp.EntityID, ClientID: "aiyori", CreatedAt: h.Now, UpdatedAt: h.Now,
	}
	if err := h.Store.InsertSignOnProvider(context.Background(), oidc); err != nil {
		t.Fatal(err)
	}
	link := identity.SignOnLink{ID: uuid.New(), UserID: bob.User.ID, ProviderID: oidc.ID, Issuer: oidc.Issuer, Subject: "bob", CreatedAt: h.Now}
	if err := h.Store.InsertSignOnLink(context.Background(), link); err != nil {
		t.Fatal(err)
	}
	h.answer = func(a *samltest.Answer) { a.NameID = "bob" }
	out, err := h.signIn(signon.SignOnStart{})
	if !errors.Is(err, identity.ErrSignOnUnknown) || out.SignedIn != nil {
		t.Fatalf("the SAML answer for bob signed in as %+v: %v", out.SignedIn, err)
	}
}

// An answer to one provider's request, posted to another's ACS, or to an
// unknown provider's, is refused.
func TestAnAnswerCountsOnlyAtItsOwnProvidersACS(t *testing.T) {
	h := newHarness(t)
	second := *h.idp
	second.EntityID = "urn:example:second"
	other := h.add(&second, "Second IdP")
	start := func(b signon.Browser) (string, error) {
		return h.signOns.StartSignOn(context.Background(), b, h.provider.ID, signon.SignOnStart{})
	}
	if _, err := h.signOnAt(h.idp, h.provider, other.ID, start); !errors.Is(err, identity.ErrSignOnRefused) {
		t.Fatalf("an answer at another provider's ACS: %v", err)
	}
	if _, err := h.signOnAt(h.idp, h.provider, uuid.New(), start); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("an answer at an unknown provider's ACS: %v", err)
	}
}

func TestAttributesMapTheSameWayEveryTime(t *testing.T) {
	attrs := map[string][]string{
		"urn:b:email": {"b@example.org"}, "urn:a:email": {"a@example.org"}, "mail": {"m@example.org"}, "urn:x:emailaddress": {"x@example.org"},
	}
	for range 20 {
		if got := attribute(attrs, emailAttributes); got != "a@example.org" {
			t.Fatalf("attribute %q", got)
		}
	}
}

// A guest invited to a channel until a date signs in through SAML as a
// guest of that channel, and is refused once its time is up and the
// sweep disabled it (docs/explanation/guests.md).
func TestAGuestSignsInThroughSAMLOnItsTerms(t *testing.T) {
	h := newHarness(t)
	admin, err := identity.PrincipalFrom(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	channel := uuid.New()
	h.readable[channel] = []uuid.UUID{admin.UserID}
	until := h.Now.AddDate(0, 0, 2)
	res, err := h.Invitations.Invites(h.admin, []invitations.InviteRequest{{
		Email: "gus@partner.example", Role: identity.RoleGuest, Guest: invitations.GuestTerms{ChannelIDs: []uuid.UUID{channel}, Until: &until},
	}})
	if err != nil || res[0].Err != nil {
		t.Fatalf("invite: %+v, %v", res, err)
	}
	h.answer = func(a *samltest.Answer) { a.NameID = "gus" }
	out, err := h.signIn(signon.SignOnStart{InviteToken: h.Token(res[0].Issued.Link), DisplayName: "Gus"})
	if err != nil || out.SignedIn == nil || out.SignedIn.User.Role != identity.RoleGuest || out.SignedIn.User.Email != "gus@partner.example" {
		t.Fatalf("the guest's sign-in: %+v, %v", out, err)
	}
	gus := out.SignedIn.User.ID
	terms := guests.New(h.Service, h.Store)
	if ids, err := terms.Channels(context.Background(), gus); err != nil || !slices.Equal(ids, []uuid.UUID{channel}) {
		t.Fatalf("the guest's channels: %v, %v", ids, err)
	}
	if listed, err := h.Store.GuestsOf(context.Background(), []uuid.UUID{gus}); err != nil || len(listed) != 1 || !listed[0].ExpiresAt.Equal(until) {
		t.Fatalf("the guest's end: %+v, %v", listed, err)
	}
	if again, err := h.signIn(signon.SignOnStart{}); err != nil || again.SignedIn.User.ID != gus {
		t.Fatalf("the guest's next sign-in: %+v, %v", again, err)
	}
	h.Advance(49 * time.Hour)
	if n, err := terms.DisableExpired(context.Background()); err != nil || n != 1 {
		t.Fatalf("the sweep: %d, %v", n, err)
	}
	if _, err := h.signIn(signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnRefused) {
		t.Fatalf("a guest past its end signed in: %v", err)
	}
}

func TestTheGroupsAttributeGivesTheGroupsAndAnOverageNone(t *testing.T) {
	groups, overage := groupsOf(map[string][]string{
		"http://schemas.microsoft.com/ws/2008/06/identity/claims/groups": {"a1", " a1"}, "groups": {"ops"}, "email": {"x@example.org"},
	})
	if !slices.Equal(groups, []string{"ops", "a1"}) || overage {
		t.Errorf("groups %v, overage %v", groups, overage)
	}
	groups, overage = groupsOf(map[string][]string{"http://schemas.microsoft.com/claims/groups.link": {"https://graph.microsoft.com/..."}})
	if groups != nil || !overage {
		t.Errorf("overage: groups %v, %v", groups, overage)
	}
}
