// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/bds421/rho-kit/security/v2/jwtutil"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/google/push"
)

const (
	audience = "https://chat.example.org/api/v1/meeting-events/google"
	account  = "aiyori-push@project.iam.gserviceaccount.com"
)

var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// google signs tokens as Google does, with a key the verifier trusts.
type google struct {
	key  *rsa.PrivateKey
	keys *jwtutil.Provider
}

func newGoogle(t *testing.T) google {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	set, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256", "n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes()),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	ks, err := jwtutil.ParseKeySet(set)
	if err != nil {
		t.Fatal(err)
	}
	return google{key: key, keys: push.KeysOf(ks, audience)}
}

// token is an RS256 token with claims over the defaults of Pub/Sub's.
func (g google) token(t *testing.T, change func(map[string]any)) string {
	t.Helper()
	claims := map[string]any{
		"iss": "https://accounts.google.com", "aud": audience, "sub": "1234", "email": account, "email_verified": true,
		"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	if change != nil {
		change(claims)
	}
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1", "typ": "JWT"})
	body, _ := json.Marshal(claims)
	signing := base64.RawURLEncoding.EncodeToString(head) + "." + base64.RawURLEncoding.EncodeToString(body)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, g.key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// Only Google's token for this URL, issued to the push subscription's
// service account with its email verified, passes; either of Google's
// issuers does.
func TestOnlyGooglesTokenForTheEndpointAndAccountVerifies(t *testing.T) {
	g := newGoogle(t)
	v := push.NewVerifier(g.keys)
	for _, iss := range []string{"https://accounts.google.com", "accounts.google.com"} {
		tok := g.token(t, func(c map[string]any) { c["iss"] = iss })
		email, err := v.Verify(t.Context(), "Bearer "+tok, now)
		if err != nil || push.SentBy(email, account) != nil {
			t.Errorf("issuer %s: %q, %v", iss, email, err)
		}
	}
	other := newGoogle(t)
	for name, header := range map[string]string{
		"no token":         "",
		"no bearer":        g.token(t, nil),
		"another audience": "Bearer " + g.token(t, func(c map[string]any) { c["aud"] = "https://elsewhere.example/push" }),
		"not verified":     "Bearer " + g.token(t, func(c map[string]any) { c["email_verified"] = false }),
		"another issuer":   "Bearer " + g.token(t, func(c map[string]any) { c["iss"] = "https://issuer.example" }),
		"expired":          "Bearer " + g.token(t, func(c map[string]any) { c["exp"] = now.Add(-time.Hour).Unix() }),
		"another key":      "Bearer " + other.token(t, nil),
	} {
		if _, err := v.Verify(t.Context(), header, now); !errors.Is(err, push.ErrUnverified) {
			t.Errorf("%s: %v, want ErrUnverified", name, err)
		}
	}
	for name, set := range map[string]string{"another account": "someone@project.iam.gserviceaccount.com", "no account set up": ""} {
		if err := push.SentBy(account, set); !errors.Is(err, push.ErrUnverified) {
			t.Errorf("%s: %v, want ErrUnverified", name, err)
		}
	}
}

// A push's message is read from its envelope and goes to the first route
// that takes it; nobody's message is acknowledged.
func TestAPushIsDecodedAndRouted(t *testing.T) {
	m, err := push.Decode([]byte(`{"message":{"data":"eyJhIjoxfQ==","attributes":{"ce-type":"t.one","ce-subject":"//x/y"},` +
		`"messageId":"42","publishTime":"2026-12-01T09:00:00Z"},"subscription":"projects/p/subscriptions/s"}`))
	if err != nil || m.ID != "42" || string(m.Data) != `{"a":1}` || m.Type() != "t.one" || m.Subject() != "//x/y" ||
		m.Subscription != "projects/p/subscriptions/s" {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := push.Decode([]byte(`{"message":{}}`)); err == nil {
		t.Error("a message without id decoded")
	}
	var got []string
	route := func(name string) push.Handler {
		return func(context.Context, push.Message) error { got = append(got, name); return nil }
	}
	r := push.Router{{Match: push.CloudEvent("t.two"), Handle: route("two")}, {Match: push.CloudEvent("t.one"), Handle: route("one")}}
	if err := r.Handle(t.Context(), m); err != nil || len(got) != 1 || got[0] != "one" {
		t.Errorf("%v %v", got, err)
	}
	if err := r.Handle(t.Context(), push.Message{ID: "gmail"}); err != nil || len(got) != 1 {
		t.Errorf("an unrouted message: %v %v", got, err)
	}
}
