// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Single sign-on (docs/explanation/sign-on.md): the OpenID Connect providers admins
// configure, the links of accounts to a provider's subject, and the
// workspace's rules for them.

// MaxSignOnProviders and MaxSignUpDomains bound what admins configure.
const (
	MaxSignOnProviders = 20
	MaxSignUpDomains   = 50
	maxClientSecret    = 1024
)

// SignOnProviderChange holds what to set; nil fields stay. An empty
// ClientSecret removes the secret (a public client). Issuer is for the
// oidc kind and TenantID for entra; the others follow from the kind. The
// saml kind takes its identity provider from IdPMetadata (pasted) or
// IdPMetadataURL (fetched now and daily; empty stops that), and its client
// is the service provider Aiyori is for it.
type SignOnProviderChange struct {
	Kind                                           *ProviderKind
	Name, Issuer, TenantID, ClientID, ClientSecret *string
	SignUpDomains                                  *[]string
	IdPMetadata, IdPMetadataURL                    *string
	VerifiesAddresses                              *bool
}

// SignOnProvider is an OpenID Connect provider people sign in with.
type SignOnProvider struct {
	ID   uuid.UUID
	Name string
	Kind ProviderKind
	// Issuer is the oidc kind's own, Google's, or the Entra tenant's.
	Issuer string
	// TenantID is the Entra tenant whose ID tokens alone count; zero for
	// the other kinds.
	TenantID uuid.UUID
	ClientID string
	// SignUpDomains are the e-mail domains whose vouched-for addresses get
	// a member account at their first sign-in through this provider, or
	// claim an imported one; empty: nobody does.
	SignUpDomains []string
	// SealedSecret is the client secret, envelope-encrypted and bound to
	// ID; nil for a public client. It is opened only for the token call.
	SealedSecret []byte
	// SAML is the saml kind's identity and service provider; nil for the
	// other kinds.
	SAML *SAMLProvider
	// VerifiesAddresses is the admin's word that a saml provider verifies
	// the addresses it sends; without it none counts as verified.
	VerifiesAddresses bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// HasSecret reports whether the provider has a client secret.
func (p SignOnProvider) HasSecret() bool { return len(p.SealedSecret) > 0 }

// SignOnOptions are what the sign-in page shows: the providers' names
// and whether passkeys are for admins only.
type SignOnOptions struct {
	Providers []SignOnProvider
	SSOOnly   bool
	// Demo is whether demo mode is on (WithDemo): the page offers a
	// one-time visit (StartDemoVisit).
	Demo bool
}

// SignOnRedirectURL is the redirect URI admins register at a provider:
// one per provider, so an answer at one provider's URL cannot complete
// another's sign-in (RFC 9207 mix-up; rho-kit's Flow checks the path).
func (s *Service) SignOnRedirectURL(providerID uuid.UUID) string {
	return s.kernel.Settings().PublicURL.JoinPath("/api/v1/sign-on/providers", url.PathEscape(providerID.String()), "callback").String()
}

// PublicSignOn lists the providers for the sign-in page; it checks no
// caller and returns no issuer, client or secret.
func (s *Service) PublicSignOn(ctx context.Context) (SignOnOptions, error) {
	providers, err := s.store.SignOnProviders(ctx)
	if err != nil {
		return SignOnOptions{}, fmt.Errorf("list providers: %w", err)
	}
	rules, err := s.store.SignOnRules(ctx)
	if err != nil {
		return SignOnOptions{}, fmt.Errorf("read the rules: %w", err)
	}
	public := make([]SignOnProvider, 0, len(providers))
	for _, p := range providers {
		if p.Enabled() {
			public = append(public, SignOnProvider{ID: p.ID, Name: p.Name})
		}
	}
	return SignOnOptions{Providers: public, SSOOnly: rules.SSOOnly, Demo: s.kernel.Demo()}, nil
}

// SignOnProviders lists the providers for admins, sealed secrets left out.
func (s *Service) SignOnProviders(ctx context.Context) ([]SignOnProvider, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	providers, err := s.store.SignOnProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}
	return providers, nil
}

// CreateSignOnProvider adds a provider. It needs an admin's browser
// session signed in within identity.FreshSession: a provider grants access
// (ADR 0009). The secret is sealed
// before it is stored and goes nowhere else. A saml provider comes
// without its identity provider, which UpdateSignOnProvider adds once the
// identity provider knows the entity ID this one answers.
func (s *Service) CreateSignOnProvider(ctx context.Context, c SignOnProviderChange) (SignOnProvider, error) {
	if err := s.kernel.RefuseInDemo("adding a sign-on provider"); err != nil {
		return SignOnProvider{}, err
	}
	p, err := s.kernel.RequireFreshAdminSession(ctx)
	if err != nil {
		return SignOnProvider{}, err
	}
	if c.Name == nil {
		return SignOnProvider{}, fmt.Errorf("%w: name is required", identity.ErrInvalidInput)
	}
	if c.IdPMetadata != nil || c.IdPMetadataURL != nil {
		return SignOnProvider{}, fmt.Errorf("%w: a saml provider takes its identity provider's metadata once created, "+
			"as the identity provider needs its entity ID first", identity.ErrInvalidInput)
	}
	now := s.now()
	provider := SignOnProvider{ID: uuid.New(), Kind: KindOIDC, CreatedAt: now, UpdatedAt: now}
	if err := s.applyProvider(ctx, &provider, c); err != nil {
		return SignOnProvider{}, err
	}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		existing, err := tx.SignOnProviders(ctx)
		if err != nil {
			return fmt.Errorf("list providers: %w", err)
		}
		if len(existing) >= MaxSignOnProviders {
			return fmt.Errorf("%w: at most %d providers", identity.ErrInvalidInput, MaxSignOnProviders)
		}
		if err := distinctIssuer(ctx, tx, provider); err != nil {
			return err
		}
		if err := tx.InsertSignOnProvider(ctx, provider); err != nil {
			return err
		}
		return identity.EmitToAdmins(ctx, tx, identity.SignOnChanged)
	})
	if err != nil {
		return SignOnProvider{}, err
	}
	s.kernel.Record(ctx, p, audit.SignOnProviderCreated, providerTarget(provider.ID),
		map[string]string{"kind": string(provider.Kind), "issuer": provider.Issuer, "signUpDomains": strings.Join(provider.SignUpDomains, ",")})
	return provider, nil
}

// UpdateSignOnProvider changes a provider, from an admin's fresh browser
// session (identity.FreshSession).
// The change is applied before the transaction, where fetching metadata,
// generating a key and sealing a secret take their time; the write then
// holds only while the provider is as it was read (else ErrConflict, to
// retry).
func (s *Service) UpdateSignOnProvider(ctx context.Context, id uuid.UUID, c SignOnProviderChange) (SignOnProvider, error) {
	p, err := s.kernel.RequireFreshAdminSession(ctx)
	if err != nil {
		return SignOnProvider{}, err
	}
	was, err := s.store.SignOnProvider(ctx, id)
	if err != nil {
		return SignOnProvider{}, err
	}
	provider := was
	if was.SAML != nil {
		saml := *was.SAML
		provider.SAML = &saml
	}
	if err := s.applyProvider(ctx, &provider, c); err != nil {
		return SignOnProvider{}, err
	}
	provider.UpdatedAt = s.now()
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := keepsItsPeople(ctx, tx, was, provider); err != nil {
			return err
		}
		if err := distinctIssuer(ctx, tx, provider); err != nil {
			return err
		}
		if err := tx.UpdateSignOnProvider(ctx, provider, was.UpdatedAt); err != nil {
			return err
		}
		return identity.EmitToAdmins(ctx, tx, identity.SignOnChanged)
	})
	if err != nil {
		return SignOnProvider{}, err
	}
	s.kernel.Record(ctx, p, audit.SignOnProviderUpdated, providerTarget(id), map[string]string{"fields": strings.Join(c.fields(), ",")})
	return provider, nil
}

// ProviderRemoval is what removing a provider takes away: its links, for
// good, and the enabled people for whom one of them is the only way in
// (no other link that signs in, no passkey the rules let them use).
type ProviderRemoval struct {
	Links, PeopleWithoutWayIn int
}

// SignOnProviderRemoval tells an admin, before DeleteSignOnProvider, what
// it would take away; an admin key may, as it may remove the provider.
func (s *Service) SignOnProviderRemoval(ctx context.Context, id uuid.UUID) (ProviderRemoval, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return ProviderRemoval{}, err
	}
	if _, err := s.store.SignOnProvider(ctx, id); err != nil {
		return ProviderRemoval{}, err
	}
	r, err := s.store.SignOnProviderRemoval(ctx, id)
	if err != nil {
		return ProviderRemoval{}, fmt.Errorf("count the removal: %w", err)
	}
	return r, nil
}

// DeleteSignOnProvider removes a provider, its links and the sessions it
// started, in one transaction; an admin key may, as removing takes access
// away. The links go: a provider added again is another provider, whose
// people sign in another way or are invited again. The provider is locked
// first, the last step of the lock order: an unlinking holds the account
// and shares the provider before it ends sessions and deletes its link,
// so it commits first, or waits and finds the link gone.
func (s *Service) DeleteSignOnProvider(ctx context.Context, id uuid.UUID) error {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	var ended []identity.Session
	var links int
	var provisioning []uuid.UUID
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.LockSignOnProvider(ctx, id); err != nil {
			return err
		}
		if ended, err = tx.EndProviderSessions(ctx, id, s.now()); err != nil {
			return fmt.Errorf("end the provider's sessions: %w", err)
		}
		if err := identity.EmitSessionsEnded(ctx, tx, usersOf(ended)...); err != nil {
			return err
		}
		if links, err = tx.DeleteSignOnLinksOfProvider(ctx, id); err != nil {
			return fmt.Errorf("remove the provider's links: %w", err)
		}
		if provisioning, err = s.disableProvisioning(ctx, tx, id); err != nil {
			return err
		}
		if err := tx.DeleteSignOnProvider(ctx, id); err != nil {
			return err
		}
		return identity.EmitToAdmins(ctx, tx, identity.SignOnChanged)
	})
	if err != nil {
		return err
	}
	for _, account := range provisioning {
		s.kernel.Record(ctx, p, audit.UserDisabled, identity.UserTarget(account), map[string]string{"provider": id.String()})
		s.kernel.AccessEnded(ctx, account)
	}
	s.kernel.Record(ctx, p, audit.SignOnProviderDeleted, providerTarget(id),
		map[string]string{"sessions": identity.SessionIDs(ended), "links": strconv.Itoa(links)})
	for _, user := range usersOf(ended) {
		s.kernel.SessionsEnded(ctx, user)
	}
	return nil
}

func (c SignOnProviderChange) fields() []string {
	var fields []string
	for name, set := range map[string]bool{
		"kind": c.Kind != nil, "name": c.Name != nil, "issuer": c.Issuer != nil, "tenantId": c.TenantID != nil,
		"clientId": c.ClientID != nil, "clientSecret": c.ClientSecret != nil, "signUpDomains": c.SignUpDomains != nil,
		"idpMetadata": c.IdPMetadata != nil, "idpMetadataUrl": c.IdPMetadataURL != nil, "verifiesAddresses": c.VerifiesAddresses != nil,
	} {
		if set {
			fields = append(fields, name)
		}
	}
	slices.Sort(fields)
	return fields
}

// applyProvider checks and applies a change, sealing a new secret.
func (s *Service) applyProvider(ctx context.Context, p *SignOnProvider, c SignOnProviderChange) error {
	was := p.Kind
	if err := applyFields(p, c); err != nil {
		return err
	}
	if p.Kind == KindSAML {
		if err := s.applySAML(ctx, p, c); err != nil {
			return err
		}
	}
	if err := settle(p, was, c.Issuer != nil); err != nil {
		return err
	}
	if p.Kind == KindSAML && p.VerifiesAddresses && entraSAML(p.Issuer) {
		return ErrEntraSAMLAddresses
	}
	if c.ClientSecret != nil && p.Kind != KindSAML {
		return s.sealSecret(ctx, p, *c.ClientSecret)
	}
	return nil
}

// applyFields checks and applies the change's fields but the secret.
func applyFields(p *SignOnProvider, c SignOnProviderChange) error {
	var err error
	if c.Kind != nil {
		p.Kind = *c.Kind
	}
	if c.Name != nil {
		if p.Name, err = identity.NormalizeName("name", *c.Name); err != nil {
			return err
		}
	}
	if c.Issuer != nil {
		if p.Issuer, err = issuerURL(*c.Issuer); err != nil {
			return err
		}
	}
	if c.TenantID != nil {
		if p.TenantID, err = entraTenant(*c.TenantID); err != nil {
			return err
		}
	}
	if c.ClientID != nil {
		if p.ClientID = strings.TrimSpace(*c.ClientID); p.ClientID == "" || len(p.ClientID) > 512 {
			return fmt.Errorf("%w: clientId must have 1 to 512 characters", identity.ErrInvalidInput)
		}
	}
	if c.SignUpDomains != nil {
		p.SignUpDomains, err = signUpDomains(*c.SignUpDomains)
	}
	return err
}

func (s *Service) sealSecret(ctx context.Context, p *SignOnProvider, secret string) error {
	if len(secret) > maxClientSecret {
		return fmt.Errorf("%w: clientSecret has at most %d bytes", identity.ErrInvalidInput, maxClientSecret)
	}
	if secret == "" {
		p.SealedSecret = nil
		return nil
	}
	if s.secrets == nil {
		return fmt.Errorf("identity: no key seals client secrets")
	}
	sealed, err := s.secrets.Seal(ctx, []byte(secret), providerTarget(p.ID))
	if err != nil {
		return fmt.Errorf("seal the client secret: %w", err)
	}
	p.SealedSecret = sealed
	return nil
}

// issuerURL accepts an https URL without query, fragment or user
// information, as OpenID Connect Discovery requires of an issuer.
func issuerURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 2048 {
		return "", fmt.Errorf("%w: issuer must be an https URL without query or fragment", identity.ErrInvalidInput)
	}
	return raw, nil
}

func providerTarget(id uuid.UUID) string { return "sign-on-providers/" + id.String() }
