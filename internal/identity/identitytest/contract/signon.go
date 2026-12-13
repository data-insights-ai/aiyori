// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// signOnCases are what a signon.Store holds of providers, links, the
// sessions they started and the rules.
var signOnCases = cases{
	{"a provider keeps what it was made with; an issuer and client are one provider's", providers},
	{"a provider changes only while it is as it was read, and goes", providerChanges},
	{"a saml provider waits for its identity provider; a refresh loses to a change", samlProviders},
	{"a provider the schema forbids is refused", invalidProviders},
	{"a subject is linked once, found by its provider alone, listed oldest first", links},
	{"a link is removed by its account only; a provider's links all at once", linkRemoval},
	{"a logout ends the sessions of a provider's subject and sid, a link's, a provider's", signOnSessions},
	{"removing a provider counts its links and the people left without a way in", providerRemoval},
	{"the rules start off and change; a transaction holds them and the issuers", signOnRules},
}

// oidc stores an OpenID Connect provider of issuer and client.
func oidc(t *testing.T, s Store, name, issuer, client string) signon.SignOnProvider {
	t.Helper()
	p := signon.SignOnProvider{ID: uuid.NewV7(), Name: name, Kind: signon.KindOIDC, Issuer: issuer, ClientID: client, CreatedAt: at(0), UpdatedAt: at(0)}
	if err := s.InsertSignOnProvider(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	return p
}

func providers(t *testing.T, s Store) {
	ctx := t.Context()
	p := signon.SignOnProvider{
		ID: uuid.NewV7(), Name: "Zitadel", Kind: signon.KindOIDC, Issuer: "https://id.example", ClientID: "aiyori",
		SignUpDomains: []string{"example.org", "example.com"}, SealedSecret: []byte("sealed"), CreatedAt: at(1), UpdatedAt: at(2),
	}
	if err := s.InsertSignOnProvider(ctx, p); err != nil {
		t.Fatal(err)
	}
	got := must(s.SignOnProvider(ctx, p.ID))(t)
	if got.Name != p.Name || got.Kind != p.Kind || got.Issuer != p.Issuer || got.ClientID != p.ClientID || !slices.Equal(got.SignUpDomains, p.SignUpDomains) ||
		!bytes.Equal(got.SealedSecret, p.SealedSecret) || got.SAML != nil || got.TenantID != (uuid.UUID{}) ||
		!got.CreatedAt.Equal(at(1)) || !got.UpdatedAt.Equal(at(2)) {
		t.Errorf("read back %+v", got)
	}
	twin := p
	twin.ID, twin.Name = uuid.NewV7(), "Twin"
	if err := s.InsertSignOnProvider(ctx, twin); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("an issuer and client twice: %v, want ErrConflict", err)
	}
	other := oidc(t, s, "Another client", p.Issuer, "other")
	oidc(t, s, "Google", "https://accounts.google.com", "aiyori")
	var names []string
	for _, x := range must(s.SignOnProviders(ctx))(t) {
		names = append(names, x.Name)
	}
	if want := []string{"Another client", "Google", "Zitadel"}; !slices.Equal(names, want) {
		t.Errorf("providers %v, want by name %v", names, want)
	}
	of := must(s.SignOnProvidersOfIssuer(ctx, p.Issuer))(t)
	gotIDs := []uuid.UUID{}
	for _, x := range of {
		gotIDs = append(gotIDs, x.ID)
	}
	if want := slices.SortedFunc(slices.Values([]uuid.UUID{p.ID, other.ID}), uuid.UUID.Compare); !slices.Equal(gotIDs, want) {
		t.Errorf("the issuer's providers %v, want by id %v", gotIDs, want)
	}
	_, err := s.SignOnProvider(ctx, uuid.NewV7())
	notFound(t, "an unknown provider", err)
}

func providerChanges(t *testing.T, s Store) {
	ctx := t.Context()
	p := oidc(t, s, "ID", "https://id.example", "aiyori")
	changed := p
	changed.Name, changed.SignUpDomains, changed.UpdatedAt = "Renamed", []string{"example.org"}, at(5)
	if err := s.UpdateSignOnProvider(ctx, changed, at(-1)); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a write over a change made meanwhile: %v, want ErrConflict", err)
	}
	if err := s.UpdateSignOnProvider(ctx, changed, p.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	got := must(s.SignOnProvider(ctx, p.ID))(t)
	if got.Name != "Renamed" || !slices.Equal(got.SignUpDomains, changed.SignUpDomains) || !got.UpdatedAt.Equal(at(5)) {
		t.Errorf("changed %+v", got)
	}
	unknown := changed
	unknown.ID = uuid.NewV7()
	if err := s.UpdateSignOnProvider(ctx, unknown, at(5)); !errors.Is(err, identity.ErrNotFound) && !errors.Is(err, identity.ErrConflict) {
		t.Errorf("an unknown provider changed: %v", err)
	}
	err := inTx(t, s, func(ctx context.Context, tx Store) error {
		notFound(t, "an unknown provider locked", tx.LockSignOnProvider(ctx, uuid.NewV7()))
		return tx.LockSignOnProvider(ctx, p.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSignOnProvider(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.SignOnProvider(ctx, p.ID)
	notFound(t, "a deleted provider", err)
	notFound(t, "a deleted provider deleted again", s.DeleteSignOnProvider(ctx, p.ID))
}

// samlWaiting stores a saml provider waiting for its identity provider.
func samlWaiting(t *testing.T, s Store) signon.SignOnProvider {
	t.Helper()
	p := signon.SignOnProvider{
		ID: uuid.NewV7(), Name: "Okta", Kind: signon.KindSAML, ClientID: "https://chat.example/saml/" + uuid.NewV7().String(),
		SAML: &signon.SAMLProvider{SealedKey: []byte("sealed-key"), Certificate: []byte("sp-cert")}, CreatedAt: at(0), UpdatedAt: at(0),
	}
	if err := s.InsertSignOnProvider(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	return p
}

func samlProviders(t *testing.T, s Store) {
	ctx := t.Context()
	p := samlWaiting(t, s)
	waiting := must(s.SignOnProvider(ctx, p.ID))(t)
	if waiting.Enabled() || waiting.SAML == nil ||
		!bytes.Equal(waiting.SAML.SealedKey, []byte("sealed-key")) || !bytes.Equal(waiting.SAML.Certificate, []byte("sp-cert")) {
		t.Fatalf("waiting %+v", waiting)
	}
	p.Issuer, p.VerifiesAddresses, p.UpdatedAt = "urn:example:idp", true, at(1)
	p.SAML = &signon.SAMLProvider{
		SSOURL: "https://idp.example.com/sso", Certificates: [][]byte{[]byte("cert-1")}, MetadataURL: "https://idp.example.com/metadata",
		SealedKey: []byte("sealed-key"), Certificate: []byte("sp-cert"),
	}
	if err := s.UpdateSignOnProvider(ctx, p, waiting.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	got := must(s.SignOnProvider(ctx, p.ID))(t)
	if !got.Enabled() || got.SAML.SSOURL != p.SAML.SSOURL || len(got.SAML.Certificates) != 1 ||
		got.SAML.MetadataURL != p.SAML.MetadataURL || !got.VerifiesAddresses {
		t.Fatalf("read back %+v (saml %+v)", got, got.SAML)
	}
	refreshed, saml := got, *got.SAML
	saml.Certificates = append(slices.Clone(saml.Certificates), []byte("cert-2"))
	refreshed.SAML, refreshed.UpdatedAt = &saml, at(2)
	if taken := must(s.UpdateSAMLMetadata(ctx, refreshed, at(0)))(t); taken {
		t.Error("a refresh over a change made meanwhile was taken")
	}
	if taken := must(s.UpdateSAMLMetadata(ctx, refreshed, got.UpdatedAt))(t); !taken {
		t.Error("a refresh was dropped")
	}
	if again := must(s.SignOnProvider(ctx, p.ID))(t); len(again.SAML.Certificates) != 2 || again.SAML.MetadataURL != p.SAML.MetadataURL || again.Name != "Okta" {
		t.Errorf("after the refresh %+v", again.SAML)
	}
	plain := oidc(t, s, "ID", "https://id.example", "aiyori")
	plain.SAML, plain.UpdatedAt = &saml, at(3)
	if taken := must(s.UpdateSAMLMetadata(ctx, plain, at(0)))(t); taken {
		t.Error("an OpenID Connect provider took saml metadata")
	}
}

func invalidProviders(t *testing.T, s Store) {
	ctx := t.Context()
	urn := signon.SignOnProvider{ID: uuid.NewV7(), Name: "x", Kind: signon.KindOIDC, Issuer: "urn:example:idp", ClientID: "c", CreatedAt: at(0), UpdatedAt: at(0)}
	if err := s.InsertSignOnProvider(ctx, urn); err == nil {
		t.Error("an OpenID Connect provider took a URN issuer")
	}
	bare := samlWaiting(t, s)
	bare.ID, bare.ClientID, bare.SAML = uuid.NewV7(), "https://chat.example/saml/bare", nil
	if err := s.InsertSignOnProvider(ctx, bare); err == nil || errors.Is(err, identity.ErrConflict) {
		t.Errorf("a saml provider without its key: %v", err)
	}
}
