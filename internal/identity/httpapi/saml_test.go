// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"uuid"

	samlcache "github.com/bds421/rho-kit/auth/saml/v2/cache"
	"github.com/bds421/rho-kit/auth/saml/v2/samltest"
	sharedcache "github.com/bds421/rho-kit/data/v2/cache"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/saml"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
)

// A SAML sign-in over HTTP: the admin adds the provider, which answers
// the entity ID and ACS for the identity provider, then gives it the
// identity provider's metadata; the service provider metadata is public,
// and the identity provider's answer posted to the ACS signs the person
// in.
func TestSAMLSignOnOverHTTP(t *testing.T) {
	mc := sharedcache.MustNewMemoryCache()
	t.Cleanup(func() { _ = mc.Close() })
	store := samlcache.New(mc, "saml:")
	admin, service := newClientWith(t, []signon.Option{
		signon.WithFlow(&signontest.SignOnFlow{}, signontest.Secrets{}), signon.WithSAML(saml.New(store, store), nil, nil),
	})
	signUp(t, admin, service)
	idp := samltest.NewIdP(t)
	rec := admin.do(http.MethodPost, "/sign-on/providers", map[string]any{
		"kind": "saml", "name": "Example IdP", "verifiesAddresses": true, "signUpDomains": []string{"example.com"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if waiting := decode[api.SignOnProvider](t, rec); waiting.Saml == nil || waiting.Saml.Enabled || waiting.Issuer != "" || waiting.Saml.AcsUrl == "" {
		t.Fatalf("the first step: %+v", waiting)
	} else {
		rec = admin.do(http.MethodPatch, "/sign-on/providers/"+waiting.Id.String(), map[string]any{"idpMetadata": string(idp.Metadata())})
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("the metadata: %d %s", rec.Code, rec.Body)
	}
	provider := decode[api.SignOnProvider](t, rec)
	if provider.Saml == nil || !provider.Saml.Enabled || provider.Issuer != idp.EntityID ||
		provider.RedirectUrl != provider.Saml.AcsUrl || provider.ClientId != provider.Saml.MetadataUrl || len(provider.Saml.CertificatesExpire) != 1 {
		t.Fatalf("provider %+v", provider)
	}

	visitor := &client{t: t, handler: admin.handler, invitations: admin.invitations}
	md := visitor.do(http.MethodGet, "/sign-on/providers/"+provider.Id.String()+"/saml/metadata", nil)
	if md.Code != http.StatusOK || md.Header().Get("Content-Type") != "application/samlmetadata+xml" || !strings.Contains(md.Body.String(), provider.Saml.AcsUrl) {
		t.Fatalf("metadata: %d %v %s", md.Code, md.Header(), md.Body)
	}
	spCert := certificateIn(t, md.Body.String())

	start := visitor.do(http.MethodPost, "/sign-on/providers/"+provider.Id.String()+"/start", map[string]string{})
	if start.Code != http.StatusOK {
		t.Fatalf("start: %d %s", start.Code, start.Body)
	}
	req, err := idp.ReadRequest(decode[api.SignOnRedirectTarget](t, start).Url, spCert)
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"SAMLResponse": {idp.Response(t, idp.Answer(req, provider.ClientId, time.Now()))}, "RelayState": {req.RelayState}}
	acs := "/api/v1/sign-on/providers/" + provider.Id.String() + "/saml/acs"
	post := httptest.NewRequestWithContext(t.Context(), http.MethodPost, acs, strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// This handler checks Origin; internal/app mounts the ACS outside it.
	post.Header.Set("Origin", origin)
	for _, c := range start.Result().Cookies() {
		post.AddCookie(c)
	}
	answer := httptest.NewRecorder()
	admin.handler.ServeHTTP(answer, post)
	if answer.Code != http.StatusSeeOther || answer.Header().Get("Location") != "/" || sessionOf(answer) == nil {
		t.Fatalf("ACS: %d %v", answer.Code, answer.Header())
	}
}

// certificateIn is the signing certificate of service provider metadata.
func certificateIn(t *testing.T, metadata string) *x509.Certificate {
	t.Helper()
	m := regexp.MustCompile(`<X509Certificate[^>]*>([^<]+)<`).FindStringSubmatch(metadata)
	if m == nil {
		t.Fatalf("no certificate in %s", metadata)
	}
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

// The ACS answers 404 for a provider that cannot take an answer, before
// looking at it.
func TestTheACSOfAnUnknownProviderIsNotFound(t *testing.T) {
	mc := sharedcache.MustNewMemoryCache()
	t.Cleanup(func() { _ = mc.Close() })
	store := samlcache.New(mc, "saml:")
	c, _ := newClientWith(t, []signon.Option{signon.WithSAML(saml.New(store, store), nil, nil)})
	form := url.Values{"SAMLResponse": {"x"}, "RelayState": {"y"}}
	acs := "/api/v1/sign-on/providers/" + uuid.New().String() + "/saml/acs"
	post := httptest.NewRequestWithContext(t.Context(), http.MethodPost, acs, strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, post)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ACS of an unknown provider: %d %v", rec.Code, rec.Header())
	}
}
