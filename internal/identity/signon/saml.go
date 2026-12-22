// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxSAMLCertificates bounds the identity provider's signing certificates
// a provider keeps: the current one and those of a rotation.
const MaxSAMLCertificates = 4

// SAMLProvider is what a saml provider keeps beside the common fields:
// the identity provider's side from its metadata and the service
// provider's own signing key.
type SAMLProvider struct {
	// SSOURL is the identity provider's SingleSignOnService (HTTP-Redirect).
	SSOURL string
	// Certificates are the identity provider's signing certificates (DER).
	Certificates [][]byte
	// MetadataURL is where the metadata is fetched from daily; empty when
	// an admin pasted it.
	MetadataURL string
	// SealedKey is the service provider's signing key (PKCS #8),
	// envelope-encrypted and bound to the provider; Certificate is its
	// certificate (DER), which the service provider's metadata publishes.
	SealedKey   []byte
	Certificate []byte
}

// SAMLClient is a saml provider as the flow needs it, its key opened. It
// lives only for one call.
type SAMLClient struct {
	SSOURL       string
	Certificates [][]byte
	Key          []byte
	Certificate  []byte
}

// SAMLMetadata is what an identity provider's metadata says.
type SAMLMetadata struct {
	EntityID     string
	SSOURL       string
	Certificates [][]byte
}

// SAMLFlow is the SAML 2.0 side of single sign-on: a Flow whose Start
// sends a signed AuthnRequest and whose Finish verifies the assertion
// posted to the provider's ACS; it has no back-channel logout.
// internal/identity/signon/saml implements it on rho-kit's auth/saml.
type SAMLFlow interface {
	Flow
	// ParseMetadata reads one identity provider's metadata.
	ParseMetadata(data []byte) (SAMLMetadata, error)
	// NewKey returns a new signing key (PKCS #8 DER) of the service
	// provider entityID and a certificate (DER) for it.
	NewKey(entityID string) (key, certificate []byte, err error)
	// Metadata is the service provider's metadata for client.
	Metadata(client SignOnClient) ([]byte, error)
}

// MetadataFetcher fetches an identity provider's metadata from an https
// URL; internal/app gives it the egress guard.
type MetadataFetcher func(ctx context.Context, url string) ([]byte, error)

// WithSAML runs SAML sign-ins through flow, fetching metadata with fetch;
// perAddress bounds the answers posted to a provider's ACS per client
// address before they are verified.
func WithSAML(flow SAMLFlow, fetch MetadataFetcher, perAddress identity.Limiter) Option {
	return func(s *Service) { s.saml, s.fetchMetadata, s.acsPerAddress = flow, fetch, perAddress }
}

// acsAddressKey is the limiter key prefix of the ACS per client address,
// whatever provider the path names.
const acsAddressKey = "saml-acs:"

// Enabled is whether a saml provider has its identity provider: made
// without one, it signs nobody in until its metadata comes. The other
// kinds are always.
func (p SignOnProvider) Enabled() bool {
	return p.Kind != KindSAML || p.Issuer != "" && p.SAML != nil && p.SAML.SSOURL != ""
}

// SAMLEntityID is the service provider's entity ID for a provider, the
// URL of its metadata: admins give it to the identity provider.
func (s *Service) SAMLEntityID(providerID uuid.UUID) string {
	return s.kernel.Settings().PublicURL.JoinPath("/api/v1/sign-on/providers", url.PathEscape(providerID.String()), "saml", "metadata").String()
}

// SAMLACSURL is the provider's AssertionConsumerService, one per
// provider, so one provider's answer cannot complete another's sign-in.
func (s *Service) SAMLACSURL(providerID uuid.UUID) string {
	return s.kernel.Settings().PublicURL.JoinPath("/api/v1/sign-on/providers", url.PathEscape(providerID.String()), "saml", "acs").String()
}

// FinishSAMLSignOn completes a SAML sign-in from the answer the identity
// provider posted to the ACS of providerID, as FinishSignOn does for
// OpenID Connect. Answers are limited per client address before they are
// verified; a provider that is unknown, of another kind or not enabled is
// identity.ErrNotFound, and an answer to another provider's request is
// refused.
func (s *Service) FinishSAMLSignOn(ctx context.Context, browser Browser, providerID uuid.UUID, userAgent string) (SignOnOutcome, error) {
	if s.saml == nil {
		return SignOnOutcome{}, identity.ErrNotFound
	}
	address := identity.ClientKey(ctx)
	if err := identity.Allow(ctx, s.acsPerAddress, acsAddressKey+address); err != nil {
		return SignOnOutcome{}, err
	}
	p, err := s.store.SignOnProvider(ctx, providerID)
	if err != nil {
		return SignOnOutcome{}, err
	}
	if p.Kind != KindSAML || !p.Enabled() {
		return SignOnOutcome{}, identity.ErrNotFound
	}
	return s.finishSignOn(ctx, s.saml, browser, userAgent, providerID)
}

// SAMLServiceMetadata is the service provider's metadata for a saml
// provider, for its identity provider to import, before it is enabled
// too. It checks no caller.
func (s *Service) SAMLServiceMetadata(ctx context.Context, providerID uuid.UUID) ([]byte, error) {
	if s.saml == nil {
		return nil, identity.ErrNotFound
	}
	p, err := s.store.SignOnProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if p.Kind != KindSAML {
		return nil, identity.ErrNotFound
	}
	client, err := s.clientOf(ctx, p)
	if err != nil {
		return nil, err
	}
	return s.saml.Metadata(client)
}

// applySAML sets a saml provider's identity provider from the metadata a
// change gives (pasted, or fetched from its URL), its entity IDs and,
// once, its service provider key. Without metadata it waits for it, not
// enabled. The identity provider's entity ID is whom its people's links
// are at, so it never changes: another one is a new provider.
func (s *Service) applySAML(ctx context.Context, p *SignOnProvider, c SignOnProviderChange) error {
	if s.saml == nil {
		return fmt.Errorf("%w: SAML is not available", identity.ErrInvalidInput)
	}
	if c.ClientID != nil || c.ClientSecret != nil && *c.ClientSecret != "" {
		return fmt.Errorf("%w: a saml provider has no clientId or clientSecret of its own", identity.ErrInvalidInput)
	}
	if p.SAML == nil {
		p.SAML = &SAMLProvider{}
	}
	if c.IdPMetadataURL != nil {
		raw := strings.TrimSpace(*c.IdPMetadataURL)
		if raw != "" && !httpsURL(raw) {
			return fmt.Errorf("%w: idpMetadataUrl must be an https URL", identity.ErrInvalidInput)
		}
		p.SAML.MetadataURL = raw
	}
	data, err := s.metadataOf(ctx, p, c)
	if err != nil {
		return err
	}
	if data != nil {
		if err := s.takeMetadata(p, data); err != nil {
			return err
		}
	}
	p.ClientID = s.SAMLEntityID(p.ID)
	if c.VerifiesAddresses != nil {
		p.VerifiesAddresses = *c.VerifiesAddresses
	}
	return s.ensureKey(ctx, p)
}

// metadataOf is the metadata a change gives: pasted, or fetched from a
// URL the change sets. Nil: the provider keeps its identity provider.
func (s *Service) metadataOf(ctx context.Context, p *SignOnProvider, c SignOnProviderChange) ([]byte, error) {
	if c.IdPMetadata != nil {
		return []byte(*c.IdPMetadata), nil
	}
	if c.IdPMetadataURL == nil || p.SAML.MetadataURL == "" {
		return nil, nil
	}
	if s.fetchMetadata == nil {
		return nil, fmt.Errorf("%w: metadata cannot be fetched here", identity.ErrInvalidInput)
	}
	data, err := s.fetchMetadata(ctx, p.SAML.MetadataURL)
	if err != nil {
		return nil, fmt.Errorf("%w: the metadata could not be fetched", identity.ErrInvalidInput)
	}
	return data, nil
}

// errEntityIDChanged refuses metadata of another identity provider.
var errEntityIDChanged = errors.New("the metadata names another entity ID")

// takeMetadata applies an identity provider's metadata to p.
func (s *Service) takeMetadata(p *SignOnProvider, data []byte) error {
	md, err := s.saml.ParseMetadata(data)
	if err != nil {
		return fmt.Errorf("%w: idpMetadata: %w", identity.ErrInvalidInput, err)
	}
	if len(md.Certificates) > MaxSAMLCertificates || len(md.EntityID) > 2048 || len(md.SSOURL) > 2048 {
		return fmt.Errorf("%w: idpMetadata names too many certificates or too long URLs", identity.ErrInvalidInput)
	}
	if p.Issuer != "" && p.Kind == KindSAML && p.SAML.SSOURL != "" && md.EntityID != p.Issuer {
		return fmt.Errorf("%w: %w; its links name the old one, so add a new provider", identity.ErrInvalidInput, errEntityIDChanged)
	}
	p.Issuer, p.SAML.SSOURL, p.SAML.Certificates = md.EntityID, md.SSOURL, md.Certificates
	return nil
}

// ensureKey generates and seals the service provider's key once.
func (s *Service) ensureKey(ctx context.Context, p *SignOnProvider) error {
	if len(p.SAML.SealedKey) > 0 {
		return nil
	}
	if s.secrets == nil {
		return errors.New("identity: no key seals service provider keys")
	}
	key, cert, err := s.saml.NewKey(p.ClientID)
	if err != nil {
		return fmt.Errorf("generate the service provider key: %w", err)
	}
	if p.SAML.SealedKey, err = s.secrets.Seal(ctx, key, spKeyBinding(p.ID)...); err != nil {
		return fmt.Errorf("seal the service provider key: %w", err)
	}
	p.SAML.Certificate = cert
	return nil
}

// httpsURL accepts an https URL without user information or fragment.
func httpsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Fragment == "" && len(raw) <= 2048
}

func spKeyBinding(id uuid.UUID) []string { return []string{providerTarget(id), "sp-key"} }

// samlClient opens a saml provider's key for one call.
func (s *Service) samlClient(ctx context.Context, p SignOnProvider) (*SAMLClient, error) {
	if s.secrets == nil {
		return nil, errors.New("identity: no key opens service provider keys")
	}
	key, err := s.secrets.Open(ctx, p.SAML.SealedKey, spKeyBinding(p.ID)...)
	if err != nil {
		return nil, fmt.Errorf("open the service provider key: %w", err)
	}
	return &SAMLClient{SSOURL: p.SAML.SSOURL, Certificates: p.SAML.Certificates, Key: key, Certificate: p.SAML.Certificate}, nil
}

// RefreshSAMLMetadata fetches the metadata of every saml provider that
// names a metadata URL and takes changed certificates or SSO URL. Metadata
// that names another entity ID is refused and audited; the provider keeps
// what it had. It needs no caller: internal/app runs it daily.
func (s *Service) RefreshSAMLMetadata(ctx context.Context) error {
	if s.saml == nil || s.fetchMetadata == nil {
		return nil
	}
	providers, err := s.store.SignOnProviders(ctx)
	if err != nil {
		return fmt.Errorf("list providers: %w", err)
	}
	var errs []error
	for _, p := range providers {
		if p.Kind != KindSAML || !p.Enabled() || p.SAML.MetadataURL == "" {
			continue
		}
		if err := s.refreshOne(ctx, p); err != nil {
			errs = append(errs, fmt.Errorf("provider %s: %w", p.ID, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) refreshOne(ctx context.Context, p SignOnProvider) error {
	data, err := s.fetchMetadata(ctx, p.SAML.MetadataURL)
	if err != nil {
		return fmt.Errorf("fetch the metadata: %w", err)
	}
	next := p
	saml := *p.SAML
	next.SAML = &saml
	if err := s.takeMetadata(&next, data); err != nil {
		reason := "invalid"
		if errors.Is(err, errEntityIDChanged) {
			reason = "entity-id-changed"
		}
		s.kernel.Audit(ctx, audit.Entry{
			Action: audit.SignOnProviderUpdated, Target: providerTarget(p.ID), Outcome: audit.OutcomeFailure,
			Details: map[string]string{"fields": "idpMetadata", "reason": reason},
		})
		return err
	}
	if next.SAML.SSOURL == p.SAML.SSOURL && slices.EqualFunc(next.SAML.Certificates, p.SAML.Certificates, bytes.Equal) {
		return nil
	}
	next.UpdatedAt = s.now()
	var taken bool
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := distinctIssuer(ctx, tx, next); err != nil {
			return err
		}
		// Only the metadata's columns, and only while the row is as it was
		// read: an admin's change meanwhile wins and this refresh is dropped.
		taken, err = tx.UpdateSAMLMetadata(ctx, next, p.UpdatedAt)
		return err
	})
	if err != nil {
		return fmt.Errorf("update the provider: %w", err)
	}
	if !taken {
		return nil
	}
	s.kernel.Audit(ctx, audit.Entry{
		Action: audit.SignOnProviderUpdated, Target: providerTarget(p.ID), Details: map[string]string{"fields": "idpMetadata"},
	})
	return nil
}
