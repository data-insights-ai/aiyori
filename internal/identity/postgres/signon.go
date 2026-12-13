// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// The store implements single sign-on's port.
var _ signon.Store = (*Store)(nil)

func toProvider(p gen.IdentitySignOnProvider) signon.SignOnProvider {
	out := signon.SignOnProvider{
		ID: p.ID, Name: p.Name, Kind: signon.ProviderKind(p.Kind), Issuer: p.Issuer,
		TenantID: maybe.Value(p.TenantID), ClientID: p.ClientID, SealedSecret: p.ClientSecret,
		SignUpDomains: p.SignUpDomains, VerifiesAddresses: p.VerifiesAddresses, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	if p.SpKey != nil {
		out.SAML = &signon.SAMLProvider{
			SSOURL: maybe.Value(p.SamlSsoUrl), Certificates: p.SamlCertificates, MetadataURL: maybe.Value(p.SamlMetadataUrl),
			SealedKey: p.SpKey, Certificate: p.SpCertificate,
		}
	}
	return out
}

// samlColumns are a provider's saml columns, NULL for the other kinds.
type samlColumns struct {
	ssoURL, metadataURL *string
	certificates        [][]byte
	key, certificate    []byte
}

func samlOf(p signon.SignOnProvider) samlColumns {
	if p.SAML == nil {
		return samlColumns{}
	}
	c := samlColumns{certificates: p.SAML.Certificates, key: p.SAML.SealedKey, certificate: p.SAML.Certificate}
	if p.SAML.SSOURL != "" { // a provider waiting for its metadata has none
		c.ssoURL = &p.SAML.SSOURL
	} else {
		c.certificates = nil
	}
	if p.SAML.MetadataURL != "" {
		c.metadataURL = &p.SAML.MetadataURL
	}
	return c
}

// toLink is a link with the issuer of its provider.
func toLink(l gen.IdentitySignOnLink, issuer string) identity.SignOnLink {
	return identity.SignOnLink{
		ID: l.ID, UserID: l.UserID, ProviderID: l.ProviderID, Issuer: issuer, Subject: l.Subject, CreatedAt: l.CreatedAt, LastUsedAt: l.LastUsedAt,
	}
}

// unique turns a violation of a unique constraint into err.
func unique(got, err error) error {
	if pg, ok := errors.AsType[*pgconn.PgError](got); ok && pg.Code == "23505" {
		return err
	}
	return got
}

// SignOnProviders implements identity.Store.
func (s *Store) SignOnProviders(ctx context.Context) ([]signon.SignOnProvider, error) {
	rows, err := s.q(ctx).SignOnProviders(ctx)
	out := make([]signon.SignOnProvider, len(rows))
	for i, p := range rows {
		out[i] = toProvider(p)
	}
	return out, err
}

// SignOnProvider implements identity.Store.
func (s *Store) SignOnProvider(ctx context.Context, id uuid.UUID) (signon.SignOnProvider, error) {
	p, err := s.q(ctx).SignOnProvider(ctx, id)
	return toProvider(p), notFound(err)
}

// InsertSignOnProvider implements identity.Store.
func (s *Store) InsertSignOnProvider(ctx context.Context, p signon.SignOnProvider) error {
	saml := samlOf(p)
	return unique(s.q(ctx).InsertSignOnProvider(ctx, gen.InsertSignOnProviderParams{
		ID: p.ID, Name: p.Name, Kind: string(p.Kind), Issuer: p.Issuer, TenantID: nonZero(p.TenantID), ClientID: p.ClientID, ClientSecret: p.SealedSecret,
		SignUpDomains: domainsOf(p), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		SamlSsoUrl: saml.ssoURL, SamlCertificates: saml.certificates, SamlMetadataUrl: saml.metadataURL,
		SpKey: saml.key, SpCertificate: saml.certificate, VerifiesAddresses: p.VerifiesAddresses,
	}), identity.ErrConflict)
}

// UpdateSignOnProvider implements identity.Store.
// A row that exists but changed since readAt is identity.ErrConflict.
func (s *Store) UpdateSignOnProvider(ctx context.Context, p signon.SignOnProvider, readAt time.Time) error {
	saml := samlOf(p)
	rows, err := s.q(ctx).UpdateSignOnProvider(ctx, gen.UpdateSignOnProviderParams{
		ID: p.ID, Name: p.Name, Kind: string(p.Kind), Issuer: p.Issuer, TenantID: nonZero(p.TenantID), ClientID: p.ClientID, ClientSecret: p.SealedSecret,
		SignUpDomains: domainsOf(p), UpdatedAt: p.UpdatedAt,
		SamlSsoUrl: saml.ssoURL, SamlCertificates: saml.certificates, SamlMetadataUrl: saml.metadataURL,
		SpKey: saml.key, SpCertificate: saml.certificate, VerifiesAddresses: p.VerifiesAddresses, ReadAt: readAt,
	})
	if err == nil && rows == 0 {
		if _, err := s.q(ctx).SignOnProvider(ctx, p.ID); err == nil {
			return fmt.Errorf("%w: the provider changed meanwhile; try again", identity.ErrConflict)
		}
	}
	return one(rows, unique(err, identity.ErrConflict), identity.ErrNotFound)
}

// UpdateSAMLMetadata implements signon.Store.
func (s *Store) UpdateSAMLMetadata(ctx context.Context, p signon.SignOnProvider, readAt time.Time) (bool, error) {
	rows, err := s.q(ctx).UpdateSAMLMetadata(ctx, gen.UpdateSAMLMetadataParams{
		ID: p.ID, ReadAt: readAt, SamlSsoUrl: &p.SAML.SSOURL, SamlCertificates: p.SAML.Certificates, UpdatedAt: p.UpdatedAt,
	})
	return rows == 1, err
}

// LockSignOnIssuers implements signon.Store.
func (s *Store) LockSignOnIssuers(ctx context.Context) error {
	return s.q(ctx).LockSignOnIssuers(ctx)
}

// SignOnProvidersOfIssuer implements signon.Store.
func (s *Store) SignOnProvidersOfIssuer(ctx context.Context, issuer string) ([]signon.SignOnProvider, error) {
	rows, err := s.q(ctx).SignOnProvidersOfIssuer(ctx, issuer)
	return mapAll(rows, toProvider), err
}

// DeleteSignOnProvider implements identity.Store.
func (s *Store) DeleteSignOnProvider(ctx context.Context, id uuid.UUID) error {
	rows, err := s.q(ctx).DeleteSignOnProvider(ctx, id)
	return one(rows, err, identity.ErrNotFound)
}

// LockSignOnProvider implements signon.Store.
func (s *Store) LockSignOnProvider(ctx context.Context, id uuid.UUID) error {
	_, err := s.q(ctx).LockSignOnProvider(ctx, id)
	return notFound(err)
}

// DeleteSignOnLinksOfProvider implements signon.Store.
func (s *Store) DeleteSignOnLinksOfProvider(ctx context.Context, id uuid.UUID) (int, error) {
	n, err := s.q(ctx).DeleteSignOnLinksOfProvider(ctx, id)
	return int(n), err
}

// InsertSignOnLink implements identity.Store.
func (s *Store) InsertSignOnLink(ctx context.Context, l identity.SignOnLink) error {
	return unique(s.q(ctx).InsertSignOnLink(ctx, gen.InsertSignOnLinkParams{
		ID: l.ID, UserID: l.UserID, ProviderID: l.ProviderID, Subject: l.Subject, CreatedAt: l.CreatedAt, LastUsedAt: l.LastUsedAt,
	}), identity.ErrSignOnTaken)
}

// SignOnLinkBySubject implements identity.Store.
func (s *Store) SignOnLinkBySubject(ctx context.Context, providerID uuid.UUID, subject string) (identity.SignOnLink, error) {
	l, err := s.q(ctx).SignOnLinkBySubject(ctx, gen.SignOnLinkBySubjectParams{ProviderID: providerID, Subject: subject})
	return toLink(l.IdentitySignOnLink, l.Issuer), notFound(err)
}

// SignOnLinksOfUser implements identity.Store.
func (s *Store) SignOnLinksOfUser(ctx context.Context, userID uuid.UUID) ([]identity.SignOnLink, error) {
	rows, err := s.q(ctx).SignOnLinksOfUser(ctx, userID)
	return mapAll(rows, func(r gen.SignOnLinksOfUserRow) identity.SignOnLink { return toLink(r.IdentitySignOnLink, r.Issuer) }), err
}

// UsableSignOnLinksOfUser implements identity.Store.
func (s *Store) UsableSignOnLinksOfUser(ctx context.Context, userID uuid.UUID) ([]identity.SignOnLink, error) {
	rows, err := s.q(ctx).UsableSignOnLinksOfUser(ctx, userID)
	return mapAll(rows, func(r gen.UsableSignOnLinksOfUserRow) identity.SignOnLink {
		return toLink(r.IdentitySignOnLink, r.Issuer)
	}), err
}

// TouchSignOnLink implements identity.Store.
func (s *Store) TouchSignOnLink(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q(ctx).TouchSignOnLink(ctx, gen.TouchSignOnLinkParams{ID: id, LastUsedAt: &at})
}

// DeleteSignOnLink implements identity.Store.
func (s *Store) DeleteSignOnLink(ctx context.Context, id, userID uuid.UUID) error {
	rows, err := s.q(ctx).DeleteSignOnLink(ctx, gen.DeleteSignOnLinkParams{ID: id, UserID: userID})
	return one(rows, err, identity.ErrNotFound)
}

// SignOnRules implements identity.Store.
func (s *Store) SignOnRules(ctx context.Context) (identity.SignOnRules, error) {
	ssoOnly, err := s.q(ctx).SignOnRules(ctx)
	return identity.SignOnRules{SSOOnly: ssoOnly}, notFound(err)
}

// ShareSignOnRules implements identity.Store.
func (s *Store) ShareSignOnRules(ctx context.Context) (identity.SignOnRules, error) {
	ssoOnly, err := s.q(ctx).ShareSignOnRules(ctx)
	return identity.SignOnRules{SSOOnly: ssoOnly}, notFound(err)
}

// LockSignOnRules implements identity.Store.
func (s *Store) LockSignOnRules(ctx context.Context) (identity.SignOnRules, error) {
	ssoOnly, err := s.q(ctx).LockSignOnRules(ctx)
	return identity.SignOnRules{SSOOnly: ssoOnly}, notFound(err)
}

// UpdateSignOnRules implements identity.Store.
func (s *Store) UpdateSignOnRules(ctx context.Context, r identity.SignOnRules) error {
	return s.q(ctx).UpdateSignOnRules(ctx, r.SSOOnly)
}

// domainsOf is p's sign-up domains, never NULL in the column.
func domainsOf(p signon.SignOnProvider) []string {
	if p.SignUpDomains == nil {
		return []string{}
	}
	return p.SignUpDomains
}

// SignOnProviderRemoval implements signon.Store.
func (s *Store) SignOnProviderRemoval(ctx context.Context, id uuid.UUID) (signon.ProviderRemoval, error) {
	r, err := s.q(ctx).SignOnProviderRemoval(ctx, id)
	return signon.ProviderRemoval{Links: int(r.Links), PeopleWithoutWayIn: int(r.PeopleWithoutWayIn)}, err
}

// CountSignOnLinksOfProvider implements signon.Store.
func (s *Store) CountSignOnLinksOfProvider(ctx context.Context, id uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountSignOnLinksOfProvider(ctx, id)
	return int(n), err
}
