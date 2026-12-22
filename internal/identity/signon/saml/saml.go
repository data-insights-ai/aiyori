// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package saml implements signon.SAMLFlow on rho-kit's auth/saml
// (docs/explanation/sign-on.md): a signed AuthnRequest (HTTP-Redirect), a
// browser binding cookie,
// a request used once, and exactly one signed assertion checked for this
// provider's ACS, audience, request, time and replay. It reads the
// attributes identity needs and keeps no session.
package saml

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/url"
	"slices"
	"strings"
	"time"
	"uuid"

	kitsaml "github.com/bds421/rho-kit/auth/saml/v2"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/browser"
)

// keyBits and keyValidity are the service provider's signing key: RSA (as
// every identity provider verifies it) for ten years, as identity
// providers pin the certificate from the metadata.
const (
	keyBits     = 3072
	keyValidity = 10 * 365 * 24 * time.Hour
)

// The attribute names an address and a name come in, matched by their
// last segment (Entra sends schema URIs) without case: the first name of
// the list that an attribute has wins, and of several attributes with
// it the first in sorted order, so an answer always maps the same way.
var (
	emailAttributes = []string{"email", "emailaddress"}
	nameAttributes  = []string{"displayname", "name"}
)

// The group attribute (Entra's claims/groups, Okta's groups) and Entra's
// overage link, which an answer carries instead of more than 150 groups:
// it is not followed, and the person's groups stay as they are.
const (
	groupsAttribute  = "groups"
	overageAttribute = "groups.link"
)

// Flow is a signon.SAMLFlow.
type Flow struct {
	flow    *kitsaml.Flow
	now     func() time.Time
	keyBits int
}

var _ signon.SAMLFlow = (*Flow)(nil)

// New returns a Flow keeping requests in flight and used assertions in
// requests and replays (rho-kit's auth/saml/cache over Redis).
func New(requests kitsaml.RequestStore, replays kitsaml.ReplayCache, opts ...kitsaml.FlowOption) *Flow {
	return &Flow{flow: kitsaml.NewFlow(requests, replays, opts...), now: time.Now, keyBits: keyBits}
}

// config is rho-kit's configuration of a client, both sides.
func config(c signon.SignOnClient) (kitsaml.Config, error) {
	cfg, err := serviceProvider(c)
	if err != nil {
		return kitsaml.Config{}, err
	}
	certs := make([]*x509.Certificate, len(c.SAML.Certificates))
	for i, der := range c.SAML.Certificates {
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return kitsaml.Config{}, fmt.Errorf("saml: an identity provider certificate: %w", err)
		}
		certs[i] = cert
	}
	cfg.IdPEntityID, cfg.IdPSSOURL, cfg.IdPCertificates = c.Issuer, c.SAML.SSOURL, certs
	return cfg, nil
}

// serviceProvider is rho-kit's configuration of a client's service
// provider side alone, which is all its metadata names.
func serviceProvider(c signon.SignOnClient) (kitsaml.Config, error) {
	if c.SAML == nil {
		return kitsaml.Config{}, errors.New("saml: not a saml provider")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(c.SAML.Key)
	if err != nil {
		return kitsaml.Config{}, fmt.Errorf("saml: the service provider key: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return kitsaml.Config{}, errors.New("saml: the service provider key is not RSA")
	}
	cert, err := x509.ParseCertificate(c.SAML.Certificate)
	if err != nil {
		return kitsaml.Config{}, fmt.Errorf("saml: the service provider certificate: %w", err)
	}
	return kitsaml.Config{SPEntityID: c.ClientID, ACSURL: c.RedirectURL, SPKey: key, SPCertificate: cert}, nil
}

// Start implements signon.Flow. A fresh sign-on asks the identity
// provider to authenticate the person again (ForceAuthn); the kit's Finish
// then refuses an assertion authenticated before the start.
func (f *Flow) Start(ctx context.Context, b signon.Browser, req signon.SignOnRequest) (string, error) {
	w, r, err := browser.Open(ctx, b)
	if err != nil {
		return "", err
	}
	cfg, err := config(req.Client)
	if err != nil {
		return "", err
	}
	return f.flow.Start(w, r, kitsaml.StartRequest{
		Config: cfg, Key: req.Client.ProviderID.String(), Data: req.Data, RedirectTo: req.RedirectTo, ForceAuthn: req.Fresh,
	})
}

// Finish implements signon.Flow. A provider removed since the start is
// refused by the lookup.
func (f *Flow) Finish(ctx context.Context, b signon.Browser, client signon.ClientOf) (signon.SignOnAnswer, error) {
	w, r, err := browser.Open(ctx, b)
	if err != nil {
		return signon.SignOnAnswer{}, err
	}
	var providerID uuid.UUID
	res, err := f.flow.Finish(w, r, func(ctx context.Context, key string) (kitsaml.Config, error) {
		id, err := uuid.Parse(key)
		if err != nil {
			return kitsaml.Config{}, fmt.Errorf("saml: provider key: %w", err)
		}
		providerID = id
		c, err := client(ctx, id)
		if err != nil {
			return kitsaml.Config{}, err
		}
		return config(c)
	})
	if err != nil {
		return signon.SignOnAnswer{}, err
	}
	if res.NameID == "" || len(res.NameID) > 255 {
		return signon.SignOnAnswer{}, errors.New("saml: the NameID must have 1 to 255 bytes")
	}
	groups, overage := groupsOf(res.Attributes)
	return signon.SignOnAnswer{
		ProviderID: providerID, Data: res.Data, RedirectTo: res.RedirectTo, Issuer: res.Issuer, Subject: res.NameID,
		Email: attribute(res.Attributes, emailAttributes), Name: attribute(res.Attributes, nameAttributes),
		Groups: groups, GroupsOverage: overage,
	}, nil
}

// groupsOf is every value of the attributes named groups, matched as the
// others are; an overage link instead reports the overage.
func groupsOf(attrs map[string][]string) ([]string, bool) {
	var values []string
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		switch strings.ToLower(lastSegment(name)) {
		case overageAttribute:
			return nil, true
		case groupsAttribute:
			values = append(values, attrs[name]...)
		}
	}
	return signon.GroupClaimValues(values), false
}

// attribute is the first value of the first attribute named one of names.
func attribute(attrs map[string][]string, names []string) string {
	sorted := slices.Sorted(maps.Keys(attrs))
	for _, want := range names {
		for _, name := range sorted {
			if values := attrs[name]; len(values) > 0 && strings.EqualFold(lastSegment(name), want) {
				return values[0]
			}
		}
	}
	return ""
}

func lastSegment(name string) string {
	return name[strings.LastIndexAny(name, "/:")+1:]
}

// VerifyLogout implements signon.Flow: SAML providers have no
// back-channel logout here (no single logout).
func (f *Flow) VerifyLogout(context.Context, signon.SignOnClient, string, func(context.Context, signon.SignOnLogout) error) error {
	return identity.ErrNotFound
}

// ParseMetadata implements signon.SAMLFlow.
func (f *Flow) ParseMetadata(data []byte) (signon.SAMLMetadata, error) {
	md, err := kitsaml.ParseIdPMetadata(data)
	if err != nil {
		return signon.SAMLMetadata{}, err
	}
	out := signon.SAMLMetadata{EntityID: md.EntityID, SSOURL: md.SSOURL, Certificates: make([][]byte, len(md.Certificates))}
	for i, cert := range md.Certificates {
		out.Certificates[i] = cert.Raw
	}
	return out, nil
}

// NewKey implements signon.SAMLFlow: an RSA key and a self-signed
// certificate named after the entity ID's host.
func (f *Flow) NewKey(entityID string) ([]byte, []byte, error) {
	key, err := rsa.GenerateKey(rand.Reader, f.keyBits)
	if err != nil {
		return nil, nil, fmt.Errorf("saml: generate the key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, nil, fmt.Errorf("saml: serial: %w", err)
	}
	host := entityID
	if u, err := url.Parse(entityID); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	now := f.now()
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: host},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(keyValidity),
		KeyUsage: x509.KeyUsageDigitalSignature,
	}
	cert, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("saml: certificate: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("saml: encode the key: %w", err)
	}
	return der, cert, nil
}

// Metadata implements signon.SAMLFlow, also for a provider still waiting
// for its identity provider: the metadata names only the service provider.
// A waiting provider signs nobody in, as signon finds no client for it to
// start or finish a sign-in with.
func (f *Flow) Metadata(client signon.SignOnClient) ([]byte, error) {
	cfg, err := serviceProvider(client)
	if err != nil {
		return nil, err
	}
	return kitsaml.Metadata(cfg, f.now())
}
