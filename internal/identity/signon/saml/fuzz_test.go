// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package saml

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	kitsaml "github.com/bds421/rho-kit/auth/saml/v2"
	samlcache "github.com/bds421/rho-kit/auth/saml/v2/cache"
	"github.com/bds421/rho-kit/auth/saml/v2/samltest"
	sharedcache "github.com/bds421/rho-kit/data/v2/cache"

	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// FuzzSAMLResponse posts arbitrary answers to a provider's ACS, as an
// identity provider or an attacker would, and reads them as identity
// provider metadata too. Its corpus is testdata/fuzz, with the genuine
// signed answer of this run's request added; go test -fuzz (make fuzz)
// explores further. One request takes every answer, and no assertion is
// remembered, so a changed answer reaches the signature check each time
// rather than a used request or a replay: an answer may sign in only as
// the genuine one does, and nothing panics.
func FuzzSAMLResponse(f *testing.F) {
	mc := sharedcache.MustNewMemoryCache()
	f.Cleanup(func() { _ = mc.Close() })
	now := time.Now()
	flow := New(keptRequests{samlcache.New(mc, "saml:")}, forgetful{}, kitsaml.WithClock(func() time.Time { return now }))
	flow.keyBits = 2048
	idp := samltest.NewIdP(f)
	client := fuzzClient(f, flow, idp)
	lookup := func(context.Context, uuid.UUID) (signon.SignOnClient, error) { return client, nil }
	rec := httptest.NewRecorder()
	opening := httptest.NewRequestWithContext(f.Context(), http.MethodPost, "https://chat.example/start", nil)
	target, err := flow.Start(f.Context(), exchange{w: rec, r: opening}, signon.SignOnRequest{Client: client})
	if err != nil {
		f.Fatal(err)
	}
	spCert, err := x509.ParseCertificate(client.SAML.Certificate)
	if err != nil {
		f.Fatal(err)
	}
	req, err := idp.ReadRequest(target, spCert)
	if err != nil {
		f.Fatal(err)
	}
	finish := func(t testing.TB, answer []byte) (signon.SignOnAnswer, error) {
		form := url.Values{"SAMLResponse": {base64.StdEncoding.EncodeToString(answer)}, "RelayState": {req.RelayState}}
		post := httptest.NewRequestWithContext(t.Context(), http.MethodPost, req.ACSURL, strings.NewReader(form.Encode()))
		post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range rec.Result().Cookies() {
			post.AddCookie(c)
		}
		return flow.Finish(t.Context(), exchange{w: httptest.NewRecorder(), r: post}, lookup)
	}
	a := idp.Answer(req, client.ClientID, now)
	a.Attributes = map[string][]string{"email": {"carol@example.org"}, "groups": {"staff"}}
	genuine, err := base64.StdEncoding.DecodeString(idp.Response(f, a))
	if err != nil {
		f.Fatal(err)
	}
	want, err := finish(f, genuine)
	if err != nil || want.Subject == "" {
		f.Fatalf("the genuine answer: %+v, %v", want, err)
	}
	f.Add(genuine)
	f.Add(idp.Metadata())
	f.Fuzz(func(t *testing.T, answer []byte) {
		_, _ = flow.ParseMetadata(answer)
		got, err := finish(t, answer)
		if err == nil && (got.Subject != want.Subject || got.Issuer != want.Issuer || got.Email != want.Email || !slices.Equal(got.Groups, want.Groups)) {
			t.Fatalf("a changed answer signed in as %+v, the genuine one as %+v", got, want)
		}
	})
}

// keptRequests hands a request out every time, so one start takes every
// answer the fuzzer posts.
type keptRequests struct{ kitsaml.RequestStore }

func (k keptRequests) Take(ctx context.Context, relayState string) (kitsaml.Request, error) {
	return k.Get(ctx, relayState)
}

// forgetful remembers no assertion, so an answer is never a replay.
type forgetful struct{}

func (forgetful) Remember(context.Context, string, time.Duration) (bool, error) { return true, nil }
func (forgetful) Forget(context.Context, string) error                          { return nil }

// fuzzClient is a saml provider's client at idp, with a key of flow's.
func fuzzClient(f *testing.F, flow *Flow, idp *samltest.IdP) signon.SignOnClient {
	f.Helper()
	id := uuid.MustParse("0193a5d0-0000-7000-8000-00000000f001")
	entityID := "https://chat.example/api/v1/sign-on/providers/" + id.String()
	key, cert, err := flow.NewKey(entityID)
	if err != nil {
		f.Fatal(err)
	}
	md, err := flow.ParseMetadata(idp.Metadata())
	if err != nil {
		f.Fatal(err)
	}
	return signon.SignOnClient{
		ProviderID: id, Kind: signon.KindSAML, Issuer: md.EntityID, ClientID: entityID, RedirectURL: entityID + "/acs",
		SAML: &signon.SAMLClient{SSOURL: md.SSOURL, Certificates: md.Certificates, Key: key, Certificate: cert},
	}
}
