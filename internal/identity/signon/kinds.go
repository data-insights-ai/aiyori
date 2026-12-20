// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ProviderKind is how a provider is set up and what its ID tokens must
// show before they create an account (docs/explanation/sign-on.md).
type ProviderKind string

// The kinds: any OpenID Connect provider, Google Workspace, one Microsoft
// Entra ID tenant, and any SAML 2.0 identity provider.
const (
	KindOIDC   ProviderKind = "oidc"
	KindGoogle ProviderKind = "google"
	KindEntra  ProviderKind = "entra"
	KindSAML   ProviderKind = "saml"
)

// GoogleIssuer is the issuer of every Google account.
const GoogleIssuer = "https://accounts.google.com"

// entraConsumers is the tenant of Microsoft's personal accounts, which a
// company's sign-on never is.
var entraConsumers = uuid.MustParse("9188040d-6c67-4c5b-b112-36a304b66dad")

// EntraIssuer is the issuer of the Entra ID tenant tenantID (v2.0
// endpoint).
func EntraIssuer(tenantID uuid.UUID) string {
	return "https://login.microsoftonline.com/" + tenantID.String() + "/v2.0"
}

// entraTenant accepts a tenant ID, a GUID in its usual form: the names
// common, organizations and consumers, which let any tenant in, and a
// domain, which Entra resolves to a tenant that may change, are refused.
func entraTenant(raw string) (uuid.UUID, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	id, err := uuid.Parse(raw)
	if err != nil || id.String() != raw || id == (uuid.UUID{}) || id == entraConsumers {
		return uuid.UUID{}, fmt.Errorf("%w: tenantId must be the tenant's ID (a GUID); "+
			"common, organizations, consumers and domains are refused", identity.ErrInvalidInput)
	}
	return id, nil
}

// settle checks a provider's fields against its kind once a change is
// applied: Google's issuer is fixed, Entra's follows from its tenant,
// and only Entra has a tenant. issuerSet is whether the change named an
// issuer, which only the oidc kind takes; an oidc provider that was of
// another kind needs one, as the fixed issuer it had is not its own.
func settle(p *SignOnProvider, was ProviderKind, issuerSet bool) error {
	if p.Kind != KindSAML {
		p.SAML, p.VerifiesAddresses = nil, false
		if p.ClientID == "" {
			return fmt.Errorf("%w: clientId is required", identity.ErrInvalidInput)
		}
	}
	switch p.Kind {
	case KindSAML:
		// applySAML set the issuer, the identity provider's entity ID.
		p.TenantID = uuid.UUID{}
	case KindOIDC:
		p.TenantID = uuid.UUID{}
		if p.Issuer == "" || was != KindOIDC && !issuerSet {
			return fmt.Errorf("%w: issuer is required", identity.ErrInvalidInput)
		}
		if kind := presetOf(p.Issuer); kind != "" {
			return fmt.Errorf("%w: this issuer is %s's: choose the kind %s, whose checks it needs", identity.ErrInvalidInput, kind, kind)
		}
		return nil
	case KindGoogle:
		p.TenantID = uuid.UUID{}
		p.Issuer = GoogleIssuer
	case KindEntra:
		if p.TenantID == (uuid.UUID{}) {
			return fmt.Errorf("%w: tenantId is required", identity.ErrInvalidInput)
		}
		p.Issuer = EntraIssuer(p.TenantID)
	default:
		return fmt.Errorf("%w: kind must be oidc, google, entra or saml", identity.ErrInvalidInput)
	}
	if issuerSet {
		return fmt.Errorf("%w: the issuer of a %s provider follows from its kind", identity.ErrInvalidInput, p.Kind)
	}
	return nil
}

// admit checks an answer against its provider's kind and returns it as
// identity uses it. An Entra token must come from the provider's tenant,
// and Entra names its person by oid: sub is pairwise per application,
// oid is what SAML's NameID and SCIM's externalId name too.
// Only Google's picture claim is taken: its address is on Google's
// picture hosts (pictures.GooglePicture), another provider's anywhere.
// An oidc provider at Google's or Microsoft's issuer, which settle
// refuses and the migration converted, is refused here too.
func admit(p SignOnProvider, a SignOnAnswer) (SignOnAnswer, error) {
	if p.Kind != KindGoogle {
		a.Picture = ""
	}
	if p.Kind == KindSAML {
		// The flow checked the issuer against the provider's; an entity ID
		// of Google's or Microsoft's OpenID Connect issuers, which settle
		// refuses, is refused here too. An identity provider's address is
		// verified only on the admin's word.
		if p.Issuer == "" || a.Issuer != p.Issuer || samlPreset(p.Issuer) != "" {
			return SignOnAnswer{}, identity.ErrSignOnRefused
		}
		a.EmailVerified = p.VerifiesAddresses && a.Email != ""
		return a, nil
	}
	if p.Kind == KindOIDC && (presetOf(p.Issuer) != "" || presetOf(a.Issuer) != "") {
		return SignOnAnswer{}, identity.ErrSignOnRefused
	}
	if p.Kind != KindEntra {
		return a, nil
	}
	if a.TenantID != p.TenantID.String() || a.ObjectID == "" {
		return SignOnAnswer{}, identity.ErrSignOnRefused
	}
	a.Subject = a.ObjectID
	return a, nil
}

// signUpAddress is the address a provider may create or claim an account
// for: one of its sign-up domains (else ErrSignOnUnknown), vouched for as
// its kind requires (vouches, else ErrSignOnUnverified).
func signUpAddress(p SignOnProvider, a SignOnAnswer) (string, error) {
	email, err := identity.NormalizeEmail(a.Email)
	if err != nil {
		return "", identity.ErrSignOnUnknown
	}
	_, domain, _ := strings.Cut(email, "@")
	if !slices.Contains(p.SignUpDomains, domain) {
		return "", identity.ErrSignOnUnknown
	}
	if !vouches(p, a, email) {
		return "", identity.ErrSignOnUnverified
	}
	return email, nil
}

// vouches reports whether p's answer vouches for email, its normalized
// address, as p's kind requires. Google vouches for a Workspace account
// by hd, its organization's domain, which a consumer account opened with
// a company address lacks: the address's own domain, or for an address on
// a secondary domain the primary one, which must then be one of the
// provider's sign-up domains. Entra vouches by xms_edov, as its email
// claim is whatever an admin typed; any other kind by email_verified.
func vouches(p SignOnProvider, a SignOnAnswer, email string) bool {
	switch p.Kind {
	case KindGoogle:
		hd := strings.ToLower(a.HostedDomain)
		_, domain, _ := strings.Cut(email, "@")
		return a.EmailVerified && hd != "" && (hd == domain || slices.Contains(p.SignUpDomains, hd))
	case KindEntra:
		return a.EmailDomainVerified
	default:
		return a.EmailVerified
	}
}

// signUpDomains lowercases, checks and sorts the domains, without repeats.
func signUpDomains(raw []string) ([]string, error) {
	if len(raw) > MaxSignUpDomains {
		return nil, fmt.Errorf("%w: signUpDomains: at most %d", identity.ErrInvalidInput, MaxSignUpDomains)
	}
	domains := make([]string, 0, len(raw))
	for _, d := range raw {
		d = strings.ToLower(strings.TrimSpace(d))
		if _, err := identity.NormalizeEmail("x@" + d); err != nil || strings.ContainsAny(d, "@ ") || !strings.Contains(d, ".") {
			return nil, fmt.Errorf("%w: signUpDomains: not a domain", identity.ErrInvalidInput)
		}
		domains = append(domains, d)
	}
	slices.Sort(domains)
	return slices.Compact(domains), nil
}

// microsoftHosts are the hosts Entra ID issues tokens from: in the public
// cloud (also in the v1.0 form), whose tenants EntraIssuer names, and in
// the national clouds, which the entra kind does not serve.
// TestEveryPresetHostIsRefusedAsOtherOpenIDConnect keeps its own list
// equal to PresetHosts, so neither drifts.
var microsoftHosts = []string{
	"login.microsoftonline.com", "login.microsoft.com", "login.windows.net", "sts.windows.net",
	"login.microsoftonline.us", "login.chinacloudapi.cn", "login.partner.microsoftonline.cn",
}

// PresetHosts are the issuer hosts that need a kind of their own, with
// that kind: as oidc they are refused (presetOf).
func PresetHosts() map[string]ProviderKind {
	hosts := map[string]ProviderKind{"accounts.google.com": KindGoogle}
	for _, h := range microsoftHosts {
		hosts[h] = KindEntra
	}
	return hosts
}

// presetOf is the kind an issuer belongs to when it is Google's or
// Microsoft's, else empty: as an oidc provider it would skip the hd, tid
// and xms_edov checks that make those providers' addresses count.
func presetOf(issuer string) ProviderKind {
	u, err := url.Parse(issuer)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "accounts.google.com":
		return KindGoogle
	case slices.Contains(microsoftHosts, host):
		return KindEntra
	}
	return ""
}

// samlPreset is the kind a SAML entity ID belongs to when it is at
// Google's or Microsoft's hosts (presetOf), else empty. Entra's own SAML
// entity ID, https://sts.windows.net/<tenant>/, passes: no OpenID Connect
// provider here has it, as presetOf refuses it for oidc and an entra
// provider's issuer is login.microsoftonline.com's.
func samlPreset(entityID string) ProviderKind {
	if entraSAML(entityID) {
		return ""
	}
	return presetOf(entityID)
}

// entraSAML reports whether entityID is Entra ID's SAML entity ID,
// https://sts.windows.net/<tenant>/.
func entraSAML(entityID string) bool {
	m := entraSAMLEntityID.FindStringSubmatch(entityID)
	if m == nil {
		return false
	}
	_, err := entraTenant(m[1])
	return err == nil
}

// ErrEntraSAMLAddresses refuses the admin's word that Entra ID's SAML
// verifies addresses: the address it sends is the user's Email field,
// which any admin of the tenant sets to any domain, and its SAML says
// nothing of the domain. Entra as the entra kind (OpenID Connect, which
// checks xms_edov) or provisioning over SCIM creates accounts instead;
// its SAML then signs in only people who have a link.
var ErrEntraSAMLAddresses = fmt.Errorf("%w: verifiesAddresses: "+
	"Entra ID's SAML address is the user's Email, which a tenant admin sets to any domain; "+
	"add Entra as entra (OpenID Connect, which checks xms_edov) or create its accounts over SCIM", identity.ErrInvalidInput)

var entraSAMLEntityID = regexp.MustCompile(`^https://sts\.windows\.net/([0-9a-f-]{36})/$`)

// distinctIssuer refuses an issuer that a provider of the other protocol
// has, and a SAML entity ID at Google's or Microsoft's hosts. Links name
// their provider, so no provider resolves another's; this keeps an
// identity provider from posing as an OpenID Connect issuer in the first
// place, whether an admin typed it or fetched metadata names it. It runs
// in the change's transaction, with the issuers locked.
func distinctIssuer(ctx context.Context, tx Store, p SignOnProvider) error {
	if p.Issuer == "" {
		return nil
	}
	if p.Kind == KindSAML && samlPreset(p.Issuer) != "" {
		return fmt.Errorf("%w: the entity ID is Google's or Microsoft's; add them as google or entra", identity.ErrInvalidInput)
	}
	if err := tx.LockSignOnIssuers(ctx); err != nil {
		return fmt.Errorf("lock the issuers: %w", err)
	}
	others, err := tx.SignOnProvidersOfIssuer(ctx, p.Issuer)
	if err != nil {
		return fmt.Errorf("list the issuer's providers: %w", err)
	}
	for _, o := range others {
		if o.ID != p.ID && (o.Kind == KindSAML || p.Kind == KindSAML) {
			return fmt.Errorf("%w: another provider has this issuer or entity ID", identity.ErrConflict)
		}
	}
	return nil
}

// keepsItsPeople refuses to change a provider's kind, tenant or issuer
// while it has links: the kind decides who a subject is (Entra's oid),
// the tenant and the issuer whose people sign in, so the links would name
// other people or none (a subject at a new issuer that equals a linked one
// would sign in as that person). An admin adds a new provider instead.
func keepsItsPeople(ctx context.Context, tx Store, was, now SignOnProvider) error {
	if was.Kind == now.Kind && was.TenantID == now.TenantID && was.Issuer == now.Issuer {
		return nil
	}
	n, err := tx.CountSignOnLinksOfProvider(ctx, was.ID)
	if err != nil {
		return fmt.Errorf("count the links: %w", err)
	}
	if n > 0 {
		return fmt.Errorf("%w: the provider has %d links, so its kind, tenant and issuer stay; add a new provider instead", identity.ErrConflict, n)
	}
	return nil
}
