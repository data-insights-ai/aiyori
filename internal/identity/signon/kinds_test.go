// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon_test

import (
	"context"
	"errors"
	"maps"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

const tenant = "0b6f5c1e-3f0a-4a63-9a43-2f3c6d1b7e55"

func TestAKindSetsTheIssuerAndEntraTakesOneTenant(t *testing.T) {
	s := newSignOnHarness(t)
	add := func(c signon.SignOnProviderChange) (signon.SignOnProvider, error) {
		c.Name, c.ClientID = new("Preset"), new("client-"+string(*c.Kind))
		return s.signOns.CreateSignOnProvider(s.admin, c)
	}
	google, err := add(signon.SignOnProviderChange{Kind: new(signon.KindGoogle)})
	if err != nil || google.Issuer != signon.GoogleIssuer {
		t.Fatalf("Google: %+v, %v", google, err)
	}
	entra, err := add(signon.SignOnProviderChange{Kind: new(signon.KindEntra), TenantID: new(" " + tenant + " ")})
	if err != nil || entra.Issuer != "https://login.microsoftonline.com/"+tenant+"/v2.0" || entra.TenantID.String() != tenant {
		t.Fatalf("Entra: %+v, %v", entra, err)
	}
	for name, c := range map[string]signon.SignOnProviderChange{
		"common":           {Kind: new(signon.KindEntra), TenantID: new("common")},
		"organizations":    {Kind: new(signon.KindEntra), TenantID: new("organizations")},
		"consumers":        {Kind: new(signon.KindEntra), TenantID: new("consumers")},
		"consumers' GUID":  {Kind: new(signon.KindEntra), TenantID: new("9188040d-6c67-4c5b-b112-36a304b66dad")},
		"a domain":         {Kind: new(signon.KindEntra), TenantID: new("contoso.onmicrosoft.com")},
		"no tenant":        {Kind: new(signon.KindEntra)},
		"Google's issuer":  {Kind: new(signon.KindGoogle), Issuer: new("https://login.example.net")},
		"no oidc issuer":   {Kind: new(signon.KindOIDC)},
		"an unknown kind":  {Kind: new(signon.ProviderKind("saml")), Issuer: new("https://login.example.net")},
		"a domain wrongly": {Kind: new(signon.KindGoogle), SignUpDomains: &[]string{"not a domain"}},
	} {
		if _, err := add(c); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = s.signOns.UpdateSignOnProvider(s.admin, entra.ID, signon.SignOnProviderChange{TenantID: new("common")})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("an Entra provider set to common: %v", err)
	}
	toOIDC := signon.SignOnProviderChange{Kind: new(signon.KindOIDC), Issuer: new("https://login.example.net")}
	moved, err := s.signOns.UpdateSignOnProvider(s.admin, google.ID, toOIDC)
	if err != nil || moved.Issuer != "https://login.example.net" {
		t.Fatalf("a kind changed: %+v, %v", moved, err)
	}
}

// Google's and Microsoft's issuers need their kind's checks (hd, tid,
// xms_edov): as Other OpenID Connect they are refused when saved, and a
// stored one is refused at sign-in.
func TestAPresetsIssuerIsRefusedAsOtherOpenIDConnect(t *testing.T) {
	s := newSignOnHarness(t)
	for _, iss := range []string{
		"https://accounts.google.com", "https://ACCOUNTS.google.com/",
		"https://login.microsoftonline.com/" + tenant + "/v2.0", "https://login.microsoftonline.com/common/v2.0",
		"https://sts.windows.net/" + tenant + "/", "https://login.microsoft.com/" + tenant + "/v2.0",
		"https://login.microsoftonline.us/" + tenant + "/v2.0",
	} {
		_, err := s.signOns.CreateSignOnProvider(s.admin, signon.SignOnProviderChange{
			Kind: new(signon.KindOIDC), Name: new("X"), Issuer: new(iss), ClientID: new("x"),
		})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s as oidc: %v", iss, err)
		}
		_, err = s.signOns.UpdateSignOnProvider(s.admin, s.provider.ID, signon.SignOnProviderChange{Issuer: new(iss)})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("an oidc provider moved to %s: %v", iss, err)
		}
	}
	stored := s.provider
	stored.ID, stored.Issuer, stored.ClientID, stored.SignUpDomains = uuid.New(), "https://accounts.google.com", "stored", []string{"example.org"}
	stored.SealedSecret = nil
	if err := s.Store.InsertSignOnProvider(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	s.provider = stored
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); !errors.Is(err, identity.ErrSignOnRefused) {
		t.Fatalf("a stored oidc provider at Google's issuer signed in: %v", err)
	}
}

// A provider that changes kind gets the new kind's issuer: the fixed one
// for Google and Entra, and for Other OpenID Connect one it must name,
// never the fixed one it had.
func TestAChangedKindSetsTheIssuerAnew(t *testing.T) {
	s := newSignOnHarness(t)
	google, err := s.signOns.UpdateSignOnProvider(s.admin, s.provider.ID, signon.SignOnProviderChange{Kind: new(signon.KindGoogle)})
	if err != nil || google.Issuer != signon.GoogleIssuer {
		t.Fatalf("oidc to google: %+v, %v", google, err)
	}
	_, err = s.signOns.UpdateSignOnProvider(s.admin, google.ID, signon.SignOnProviderChange{Kind: new(signon.KindOIDC)})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("google to oidc kept Google's issuer: %v", err)
	}
	entra, err := s.signOns.UpdateSignOnProvider(s.admin, google.ID, signon.SignOnProviderChange{Kind: new(signon.KindEntra), TenantID: new(tenant)})
	if err != nil || entra.Issuer != signon.EntraIssuer(entra.TenantID) {
		t.Fatalf("google to entra: %+v, %v", entra, err)
	}
	_, err = s.signOns.UpdateSignOnProvider(s.admin, entra.ID, signon.SignOnProviderChange{Kind: new(signon.KindOIDC)})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("entra to oidc kept the tenant's issuer: %v", err)
	}
	toOIDC := signon.SignOnProviderChange{Kind: new(signon.KindOIDC), Issuer: new("https://login.example.net")}
	back, err := s.signOns.UpdateSignOnProvider(s.admin, entra.ID, toOIDC)
	if err != nil || back.Issuer != "https://login.example.net" || back.TenantID != (uuid.UUID{}) {
		t.Fatalf("entra to oidc with an issuer: %+v, %v", back, err)
	}
}

// A provider's kind, tenant and issuer decide who its subjects are, so
// they stay while it has links: another issuer's subject of the same value
// would sign in as the linked person. The admin adds a new provider instead.
func TestAProviderWithLinksKeepsItsKindTenantAndIssuer(t *testing.T) {
	s := newSignOnHarness(t)
	s.signUpFor("example.org")
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); err != nil {
		t.Fatal(err)
	}
	_, err := s.signOns.UpdateSignOnProvider(s.admin, s.provider.ID, signon.SignOnProviderChange{Kind: new(signon.KindGoogle)})
	if !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the kind of a provider with a link: %v", err)
	}
	_, err = s.signOns.UpdateSignOnProvider(s.admin, s.provider.ID, signon.SignOnProviderChange{Issuer: new("https://other-idp.example.org")})
	if !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the issuer of a provider with a link: %v", err)
	}
	_, err = s.signOns.UpdateSignOnProvider(s.admin, s.provider.ID, signon.SignOnProviderChange{Name: new("Renamed"), Kind: new(signon.KindOIDC)})
	if err != nil {
		t.Fatalf("the same kind again: %v", err)
	}
	entra, err := s.signOns.CreateSignOnProvider(s.admin, signon.SignOnProviderChange{
		Kind: new(signon.KindEntra), Name: new("Entra"), TenantID: new(tenant), ClientID: new("aiyori"), SignUpDomains: &[]string{"example.org"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.provider = entra
	s.flow.Person = signon.SignOnAnswer{Subject: "pairwise", ObjectID: "oid-dave", TenantID: tenant, Email: "dave@example.org", EmailDomainVerified: true}
	if _, err := s.signOn(context.Background(), signon.SignOnStart{}); err != nil {
		t.Fatal(err)
	}
	_, err = s.signOns.UpdateSignOnProvider(s.admin, entra.ID, signon.SignOnProviderChange{TenantID: new(uuid.New().String())})
	if !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the tenant of a provider with a link: %v", err)
	}
}

// Every host the code treats as Google's or Microsoft's is refused as
// Other OpenID Connect, and the list here equals PresetHosts: a host
// added to or dropped from one without the other fails.
func TestEveryPresetHostIsRefusedAsOtherOpenIDConnect(t *testing.T) {
	want := map[string]signon.ProviderKind{
		"accounts.google.com":       signon.KindGoogle,
		"login.microsoftonline.com": signon.KindEntra, "login.microsoft.com": signon.KindEntra,
		"login.windows.net": signon.KindEntra, "sts.windows.net": signon.KindEntra,
		"login.microsoftonline.us": signon.KindEntra, "login.chinacloudapi.cn": signon.KindEntra,
		"login.partner.microsoftonline.cn": signon.KindEntra,
	}
	if got := signon.PresetHosts(); !maps.Equal(got, want) {
		t.Fatalf("the preset hosts %v, want %v", got, want)
	}
	s := newSignOnHarness(t)
	for host := range want {
		iss := "https://" + host + "/" + tenant + "/v2.0"
		_, err := s.signOns.CreateSignOnProvider(s.admin, signon.SignOnProviderChange{
			Kind: new(signon.KindOIDC), Name: new("X"), Issuer: new(iss), ClientID: new("x"),
		})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s as oidc: %v", iss, err)
		}
	}
}
