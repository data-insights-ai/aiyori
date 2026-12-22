// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oidc_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"uuid"

	kitoauth "github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/auth/oauth2/v2/oauth2test"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/oidc"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
)

// kinds is single sign-on through rho-kit's flow, each provider at its own
// local issuer, which stands in for Google's or the Entra tenant's: the
// provider is stored with the local issuer, the kind's other rules apply.
type kinds struct {
	t       *testing.T
	stack   *identitytest.Stack
	signOns *signon.Service
	log     *audittest.Recorder
	issuers map[string]*oauth2test.Issuer
}

func newKinds(t *testing.T) *kinds {
	t.Helper()
	k := &kinds{t: t, log: &audittest.Recorder{}, issuers: map[string]*oauth2test.Issuer{}}
	calls := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		iss, ok := k.issuers[r.URL.Host]
		if !ok {
			return nil, errors.New("no local issuer at " + r.URL.Host)
		}
		return iss.Client().Transport.RoundTrip(r)
	})}
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), calls)
	if err != nil {
		t.Fatal(err)
	}
	k.stack = identitytest.NewStack(t, identity.WithAudit(k.log))
	k.signOns = signon.New(k.stack.Service, k.stack.Store, signon.WithFlow(flow, signontest.Secrets{}))
	return k
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// add stores p, signing up example.org, at a new local issuer.
func (k *kinds) add(p signon.SignOnProvider) (signon.SignOnProvider, *oauth2test.Issuer) {
	k.t.Helper()
	p.ID, p.Name, p.ClientID = uuid.New(), string(p.Kind), "aiyori"
	if p.SignUpDomains == nil {
		p.SignUpDomains = []string{"example.org"}
	}
	iss := oauth2test.NewIssuer(k.t, "aiyori", "", k.signOns.SignOnRedirectURL(p.ID))
	p.Issuer = iss.URL()
	k.issuers[strings.TrimPrefix(iss.URL(), "https://")] = iss
	if err := k.stack.Store.InsertSignOnProvider(context.Background(), p); err != nil {
		k.t.Fatal(err)
	}
	return p, iss
}

// signOn signs in at p's issuer as claims say.
func (k *kinds) signOn(p signon.SignOnProvider, iss *oauth2test.Issuer, claims map[string]any) (signon.SignOnOutcome, error) {
	k.t.Helper()
	return k.signOnWith(p, iss, claims, signon.SignOnStart{})
}

// signOnWith signs in at p's issuer as claims say, started as start says.
func (k *kinds) signOnWith(p signon.SignOnProvider, iss *oauth2test.Issuer, claims map[string]any, start signon.SignOnStart) (signon.SignOnOutcome, error) {
	k.t.Helper()
	iss.SetClaims(claims)
	recorder := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(k.t.Context(), http.MethodPost, "/start", nil)
	target, err := k.signOns.StartSignOn(k.t.Context(), exchange{recorder, req}, p.ID, start)
	if err != nil {
		k.t.Fatal(err)
	}
	return k.signOns.FinishSignOn(k.t.Context(), exchange{httptest.NewRecorder(), callback(k.t, iss, target, recorder)}, "Firefox")
}

// refused reports whether the last sign-on failed and was audited so.
func (k *kinds) refused(err, want error, reason string) bool {
	entries := k.log.Entries()
	last := entries[len(entries)-1]
	return errors.Is(err, want) && last.Action == audit.SessionSignInFailed && last.Details["reason"] == reason
}

func TestGoogleSignsUpOnlyItsWorkspaceDomains(t *testing.T) {
	k := newKinds(t)
	google, iss := k.add(signon.SignOnProvider{Kind: signon.KindGoogle, SignUpDomains: []string{"example.net", "example.org"}})
	carol := map[string]any{"sub": "g-carol", "email": "carol@example.org", "email_verified": true, "name": "Carol"}
	if _, err := k.signOn(google, iss, carol); !k.refused(err, identity.ErrSignOnUnverified, "unverified") {
		t.Fatalf("a consumer account (no hd) with a company address: %v", err)
	}
	carol["hd"] = "other.org"
	if _, err := k.signOn(google, iss, carol); !k.refused(err, identity.ErrSignOnUnverified, "unverified") {
		t.Fatalf("an hd that is not a sign-up domain: %v", err)
	}
	// hd is the organization's primary domain for an address on a
	// secondary one; both are the provider's.
	erin, err := k.signOn(google, iss, map[string]any{"sub": "g-erin", "email": "erin@example.net", "email_verified": true, "hd": "example.org"})
	if err != nil || erin.SignedIn.User.Email != "erin@example.net" {
		t.Fatalf("an address on a secondary domain: %+v, %v", erin, err)
	}
	_, err = k.signOn(google, iss, map[string]any{"sub": "g-dave", "email": "dave@other.org", "email_verified": true, "hd": "other.org"})
	if !k.refused(err, identity.ErrSignOnUnknown, "unknown") {
		t.Fatalf("an address whose domain is not a sign-up domain: %v", err)
	}
	carol["hd"] = "example.org"
	out, err := k.signOn(google, iss, carol)
	if err != nil || out.SignedIn.User.Role != identity.RoleMember || out.SignedIn.User.Email != "carol@example.org" {
		t.Fatalf("a Workspace account of a sign-up domain: %+v, %v", out, err)
	}
	delete(carol, "hd")
	if again, err := k.signOn(google, iss, carol); err != nil || again.SignedIn.User.ID != out.SignedIn.User.ID {
		t.Fatalf("a linked account signs in as before: %+v, %v", again, err)
	}
}

func TestEntraTakesItsTenantAndNamesThePersonByOID(t *testing.T) {
	k := newKinds(t)
	tenant := uuid.New()
	entra, iss := k.add(signon.SignOnProvider{Kind: signon.KindEntra, TenantID: tenant})
	carol := map[string]any{"sub": "pairwise-1", "oid": "oid-carol", "tid": uuid.New().String(), "email": "carol@example.org", "xms_edov": true, "name": "Carol"}
	if _, err := k.signOn(entra, iss, carol); !k.refused(err, identity.ErrSignOnRefused, "refused") {
		t.Fatalf("a token of another tenant: %v", err)
	}
	carol["tid"] = tenant.String()
	delete(carol, "xms_edov")
	carol["email_verified"] = true
	if _, err := k.signOn(entra, iss, carol); !k.refused(err, identity.ErrSignOnUnverified, "unverified") {
		t.Fatalf("an address without xms_edov: %v", err)
	}
	carol["xms_edov"] = true
	out, err := k.signOn(entra, iss, carol)
	if err != nil || out.SignedIn.User.Role != identity.RoleMember {
		t.Fatalf("a sign-up with xms_edov: %+v, %v", out, err)
	}
	link, err := k.stack.Store.SignOnLinkBySubject(t.Context(), entra.ID, "oid-carol")
	if err != nil || link.UserID != out.SignedIn.User.ID {
		t.Fatalf("the link by oid: %+v, %v", link, err)
	}
	carol["sub"] = "pairwise-2" // another application's sub, the same person
	if again, err := k.signOn(entra, iss, carol); err != nil || again.SignedIn.User.ID != out.SignedIn.User.ID {
		t.Fatalf("the same oid: %+v, %v", again, err)
	}
}

func TestAProviderSignsUpOnlyTheDomainsItLists(t *testing.T) {
	k := newKinds(t)
	_, _ = k.add(signon.SignOnProvider{Kind: signon.KindOIDC})
	other, iss := k.add(signon.SignOnProvider{Kind: signon.KindOIDC, SignUpDomains: []string{"partner.example"}})
	_, err := k.signOn(other, iss, map[string]any{"sub": "x", "email": "carol@example.org", "email_verified": true})
	if !k.refused(err, identity.ErrSignOnUnknown, "unknown") {
		t.Fatalf("a domain another provider lists: %v", err)
	}
	_, err = k.signOn(other, iss, map[string]any{"sub": "y", "email": "erin@partner.example", "email_verified": false})
	if !k.refused(err, identity.ErrSignOnUnverified, "unverified") {
		t.Fatalf("an address not verified: %v", err)
	}
}

func TestAnImportedAccountIsClaimedOnceAndOneWithAPasskeyNever(t *testing.T) {
	k := newKinds(t)
	k.stack.Admin()
	bob := k.stack.Member() // bob@example.org, a passkey
	google, iss := k.add(signon.SignOnProvider{Kind: signon.KindGoogle})
	_, err := k.signOn(google, iss, map[string]any{"sub": "g-bob", "email": "bob@example.org", "email_verified": true, "hd": "example.org"})
	if !errors.Is(err, identity.ErrSignOnUnknown) {
		t.Fatalf("an account with a passkey was linked by its address: %v", err)
	}
	if links, _ := k.stack.Store.SignOnLinksOfUser(t.Context(), bob.User.ID); len(links) != 0 {
		t.Fatalf("bob was linked: %+v", links)
	}
	imports := records.New(k.stack.Service, k.stack.Store)
	frank, _, err := imports.ImportPerson(t.Context(), uuid.New(), "frank@example.org", "Frank", false)
	if err != nil {
		t.Fatal(err)
	}
	gone, _, _ := imports.ImportPerson(t.Context(), uuid.New(), "gina@example.org", "Gina", true)
	boss, _, _ := imports.ImportPerson(t.Context(), uuid.New(), "hank@example.org", "Hank", false)
	if err := k.stack.Store.SetUserRole(t.Context(), boss, identity.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	// A link to a provider removed since is no way in, but the
	// account is still not anyone's to claim by address.
	ivy, _, _ := imports.ImportPerson(t.Context(), uuid.New(), "ivy@example.org", "Ivy", false)
	err = k.stack.Store.InsertSignOnLink(t.Context(), identity.SignOnLink{
		ID: uuid.New(), UserID: ivy, ProviderID: uuid.New(), Issuer: "https://gone.example", Subject: "ivy", CreatedAt: k.stack.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	// A guest without a way in (docs/explanation/guests.md) is no member to claim either.
	jo, _, _ := imports.ImportPerson(t.Context(), uuid.New(), "jo@example.org", "Jo", false)
	if err := k.stack.Store.SetUserRole(t.Context(), jo, identity.RoleGuest); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"hank", "ivy", "jo"} {
		_, err := k.signOn(google, iss, map[string]any{"sub": "g-" + who, "email": who + "@example.org", "email_verified": true, "hd": "example.org"})
		if !errors.Is(err, identity.ErrSignOnUnknown) {
			t.Fatalf("%s's imported account (an admin's, one with a link, a guest's) was claimed: %v", who, err)
		}
	}
	out, err := k.signOn(google, iss, map[string]any{"sub": "g-frank", "email": "frank@example.org", "email_verified": true, "hd": "example.org"})
	if err != nil || out.SignedIn.User.ID != frank {
		t.Fatalf("the imported account was not claimed: %+v, %v", out, err)
	}
	if !slices.ContainsFunc(k.log.Entries(), func(e audit.Entry) bool {
		return e.Action == audit.SignOnAccountClaimed && e.Target == identity.UserTarget(frank)
	}) {
		t.Fatalf("the claim was not audited: %+v", k.log.Entries())
	}
	_, err = k.signOn(google, iss, map[string]any{"sub": "g-frank-2", "email": "frank@example.org", "email_verified": true, "hd": "example.org"})
	if !errors.Is(err, identity.ErrSignOnUnknown) {
		t.Fatalf("a claimed account was claimed again: %v", err)
	}
	_, err = k.signOn(google, iss, map[string]any{"sub": "g-gina", "email": "gina@example.org", "email_verified": true, "hd": "example.org"})
	if !errors.Is(err, identity.ErrSignOnUnknown) || gone == (uuid.UUID{}) {
		t.Fatalf("a disabled import was claimed: %v", err)
	}
}

// ssoOnly names Ada the emergency account and turns "SSO only" on.
func (k *kinds) ssoOnly(asAda context.Context, ada uuid.UUID) {
	k.t.Helper()
	if _, err := emergency.New(k.stack.Service, k.stack.Store).Set(asAda, []uuid.UUID{ada}); err != nil {
		k.t.Fatal(err)
	}
	if _, err := k.signOns.UpdateSignOnRules(asAda, identity.SignOnRules{SSOOnly: true}); err != nil {
		k.t.Fatal(err)
	}
}

// waysIn are the account's passkeys and links.
func (k *kinds) waysIn(id uuid.UUID) (passkeys, links int) {
	k.t.Helper()
	p, err := k.stack.Store.PasskeysOfUser(k.t.Context(), id)
	if err != nil {
		k.t.Fatal(err)
	}
	l, err := k.stack.Store.SignOnLinksOfUser(k.t.Context(), id)
	if err != nil {
		k.t.Fatal(err)
	}
	return len(p), len(l)
}

// Under "SSO only" a member whose passkeys it deleted gets back in with an
// admin's recovery invitation, mailed to their confirmed address and
// accepted only through the provider, which links the account. A
// provider an admin controls gets nowhere without the mailed link, and an
// unconfirmed address is the operator's to recover.
func TestUnderSSOOnlyAnAdminsRecoveryLinksAMemberThroughTheProvider(t *testing.T) {
	k := newKinds(t)
	ada := k.stack.Admin()
	asAda := k.stack.As(ada.Token)
	carol := k.stack.MailedMember(asAda, "carol@example.org", "Carol")
	bob := k.stack.Member() // registered with a handed link: unconfirmed
	google, iss := k.add(signon.SignOnProvider{Kind: signon.KindGoogle})
	k.ssoOnly(asAda, ada.User.ID)
	asCarol := map[string]any{"sub": "g-carol", "email": "carol@example.org", "email_verified": true, "hd": "example.org"}

	if _, err := k.signOn(google, iss, asCarol); !errors.Is(err, identity.ErrSignOnUnknown) {
		t.Fatalf("a provider vouching for her address took her account over: %v", err)
	}
	if _, links := k.waysIn(carol.User.ID); links != 0 {
		t.Fatalf("a sign-on without the mailed link linked her account: %d links", links)
	}
	if _, err := k.stack.Invitations.Invite(asAda, bob.User.Email, identity.RoleMember); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an unconfirmed member recovered by an admin: %v", err)
	}
	if _, err := k.stack.Invitations.Invite(asAda, "new@example.org", identity.RoleMember); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a new member invited under SSO only: %v", err)
	}
	issued, err := k.stack.Invitations.Invite(asAda, carol.User.Email, identity.RoleMember)
	if err != nil || !issued.Mailed || issued.Link != "" {
		t.Fatalf("the recovery: %+v, %v, want mailed and no link for the admin", issued, err)
	}
	token := k.stack.Token(k.stack.Mail.RecoveryLink(carol.User.ID))
	if _, err := k.stack.Accounts.BeginRegistration(t.Context(), token, "", "Laptop"); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("the recovery registered a passkey under SSO only: %v", err)
	}
	out, err := k.signOnWith(google, iss, asCarol, signon.SignOnStart{InviteToken: token})
	if err != nil || out.SignedIn == nil || out.SignedIn.User.ID != carol.User.ID {
		t.Fatalf("the recovery accepted through the provider: %+v, %v", out, err)
	}
	if passkeys, links := k.waysIn(carol.User.ID); passkeys != 0 || links != 1 {
		t.Errorf("after the recovery %d passkeys and %d links, want none and one", passkeys, links)
	}
	again, err := k.signOn(google, iss, asCarol)
	if err != nil || again.SignedIn == nil || again.SignedIn.User.ID != carol.User.ID {
		t.Errorf("her next sign-on: %+v, %v", again, err)
	}
}

// Under "SSO only" the operator's invitation (aiyori invite) lets an admin
// without a link back in through the provider: it links the account and
// adds no passkey.
func TestUnderSSOOnlyTheOperatorsInvitationLinksAnAdminThroughTheProvider(t *testing.T) {
	k := newKinds(t)
	ada := k.stack.Admin()
	asAda := k.stack.As(ada.Token)
	first, err := k.stack.Invitations.Bootstrap(t.Context(), "grace@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	grace, _ := k.stack.Register(first.Link, "Grace")
	google, iss := k.add(signon.SignOnProvider{Kind: signon.KindGoogle})
	k.ssoOnly(asAda, ada.User.ID)
	recovery, err := k.stack.Invitations.Bootstrap(t.Context(), "grace@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	asGrace := map[string]any{"sub": "g-grace", "email": "grace@example.org", "email_verified": true, "hd": "example.org"}
	out, err := k.signOnWith(google, iss, asGrace, signon.SignOnStart{InviteToken: k.stack.Token(recovery.Link)})
	if err != nil || out.SignedIn == nil || out.SignedIn.User.ID != grace.User.ID || out.SignedIn.User.Role != identity.RoleAdmin {
		t.Fatalf("the operator's invitation accepted through the provider: %+v, %v", out, err)
	}
	if passkeys, links := k.waysIn(grace.User.ID); passkeys != 0 || links != 1 {
		t.Errorf("after it %d passkeys and %d links, want none and one", passkeys, links)
	}
}

// A recovery is accepted through any enabled provider, one without
// sign-up domains too, but only when its answer vouches for exactly the
// invited address: an answer for another address, or one the provider did
// not verify, is refused and links nothing.
func TestARecoveryLinksOnlyTheProviderAccountOfTheInvitedAddress(t *testing.T) {
	k := newKinds(t)
	ada := k.stack.Admin()
	asAda := k.stack.As(ada.Token)
	carol := k.stack.MailedMember(asAda, "carol@example.org", "Carol")
	corp, iss := k.add(signon.SignOnProvider{Kind: signon.KindOIDC, SignUpDomains: []string{}})
	k.ssoOnly(asAda, ada.User.ID)
	if _, err := k.stack.Invitations.Invite(asAda, carol.User.Email, identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	token := k.stack.Token(k.stack.Mail.RecoveryLink(carol.User.ID))
	options, err := k.signOns.InviteSignOnOf(t.Context(), token)
	if err != nil || options.Passkey || len(options.Providers) != 1 || options.Providers[0].ID != corp.ID {
		t.Fatalf("the join page's options %+v, %v, want the provider and no passkey", options, err)
	}
	start := signon.SignOnStart{InviteToken: token}
	_, err = k.signOnWith(corp, iss, map[string]any{"sub": "mallory", "email": "mallory@example.org", "email_verified": true}, start)
	if !k.refused(err, identity.ErrSignOnOtherAddress, "address") {
		t.Fatalf("an answer for another address: %v", err)
	}
	_, err = k.signOnWith(corp, iss, map[string]any{"sub": "c-carol", "email": "carol@example.org", "email_verified": false}, start)
	if !k.refused(err, identity.ErrSignOnUnverified, "unverified") {
		t.Fatalf("an answer that does not verify the address: %v", err)
	}
	if _, links := k.waysIn(carol.User.ID); links != 0 {
		t.Fatalf("a refused answer linked carol: %d", links)
	}
	out, err := k.signOnWith(corp, iss, map[string]any{"sub": "c-carol", "email": "Carol@example.org", "email_verified": true}, start)
	if err != nil || out.SignedIn == nil || out.SignedIn.User.ID != carol.User.ID {
		t.Fatalf("the recovery with her own verified address: %+v, %v", out, err)
	}
	if _, links := k.waysIn(carol.User.ID); links != 1 {
		t.Errorf("after it %d links, want one", links)
	}
}

// A new person's invitation outside "SSO only" takes the provider's
// account as it comes; under it, only one vouched for at the invited
// address.
func TestANewPersonsInvitationChecksTheAddressOnlyUnderSSOOnly(t *testing.T) {
	k := newKinds(t)
	ada := k.stack.Admin()
	asAda := k.stack.As(ada.Token)
	corp, iss := k.add(signon.SignOnProvider{Kind: signon.KindOIDC, SignUpDomains: []string{}})
	other := map[string]any{"sub": "z-1", "email": "someone@example.net", "email_verified": true}
	zed, err := k.stack.Invitations.Bootstrap(t.Context(), "zed@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.signOnWith(corp, iss, other, signon.SignOnStart{InviteToken: k.stack.Token(zed.Link)}); err != nil {
		t.Fatalf("a new person's invitation outside SSO only: %v", err)
	}
	k.ssoOnly(asAda, ada.User.ID)
	yan, err := k.stack.Invitations.Bootstrap(t.Context(), "yan@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	other["sub"] = "z-2"
	_, err = k.signOnWith(corp, iss, other, signon.SignOnStart{InviteToken: k.stack.Token(yan.Link)})
	if !k.refused(err, identity.ErrSignOnOtherAddress, "address") {
		t.Fatalf("a new person's invitation under SSO only, another address: %v", err)
	}
}
