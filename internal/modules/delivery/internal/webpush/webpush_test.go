// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webpush_test

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/webpush"
)

func b64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The example of RFC 8291, Appendix A.
func TestEncryptionMatchesRFC8291(t *testing.T) {
	ua, err := ecdh.P256().NewPrivateKey(b64(t, "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"))
	if err != nil {
		t.Fatal(err)
	}
	as, err := ecdh.P256().NewPrivateKey(b64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	shared, err := as.ECDH(ua.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	got, err := webpush.Seal(shared, b64(t, "BTBZMqHH6r4Tts7J_aSIgg"), b64(t, "DGv6ra1nlYgDCS1FRnbzlw"),
		ua.PublicKey().Bytes(), as.PublicKey().Bytes(), []byte("When I grow up, I want to be a watermelon"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8" +
		"wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if g := base64.RawURLEncoding.EncodeToString(got); g != want {
		t.Errorf("got %s\nwant %s", g, want)
	}
}

// decrypt is the browser's side of RFC 8291.
func decrypt(t *testing.T, ua *ecdh.PrivateKey, auth, body []byte) []byte {
	t.Helper()
	salt, idlen := body[:16], int(body[20])
	asPublic := body[21 : 21+idlen]
	as, err := ecdh.P256().NewPublicKey(asPublic)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := ua.ECDH(as)
	if err != nil {
		t.Fatal(err)
	}
	info := append(append([]byte("WebPush: info\x00"), ua.PublicKey().Bytes()...), asPublic...)
	ikm, _ := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
	if err != nil {
		t.Fatal(err)
	}
	if plain[len(plain)-1] != 0x02 {
		t.Fatal("no last-record delimiter")
	}
	return plain[:len(plain)-1]
}

func vapidKey(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func TestSendPostsAnEncryptedSignedPush(t *testing.T) {
	key, keyPEM := vapidKey(t)
	browser, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	var got *http.Request
	var body []byte
	push := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, body = r, must(io.ReadAll(r.Body))
		w.WriteHeader(http.StatusCreated)
	}))
	defer push.Close()
	s, err := webpush.New(keyPEM, "mailto:operator@example.org")
	if err != nil {
		t.Fatal(err)
	}
	s = s.Through(push.Client())
	s.SetClock(func() time.Time { return time.Unix(1_800_000_000, 0) })
	sub := delivery.Subscription{Endpoint: push.URL + "/push/abc", P256dh: browser.PublicKey().Bytes(), Auth: auth}
	if err := s.Send(t.Context(), sub, []byte(`{"title":"Aiyori"}`)); err != nil {
		t.Fatal(err)
	}
	if string(decrypt(t, browser, auth, body)) != `{"title":"Aiyori"}` {
		t.Error("the browser cannot read the push")
	}
	if got.Header.Get("Content-Encoding") != "aes128gcm" || got.Header.Get("Urgency") != "high" || got.Header.Get("TTL") != "43200" {
		t.Errorf("headers: %v", got.Header)
	}
	checkVAPID(t, got.Header.Get("Authorization"), key, push.URL, s.PublicKey())
}

func checkVAPID(t *testing.T, header string, key *ecdsa.PrivateKey, origin, public string) {
	t.Helper()
	token, k, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	if !ok || k != public {
		t.Fatalf("Authorization: %q", header)
	}
	parts := strings.Split(token, ".")
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(b64(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Aud != origin || claims.Sub != "mailto:operator@example.org" || claims.Exp != 1_800_000_000+12*3600 {
		t.Errorf("claims: %+v", claims)
	}
	sig := b64(t, parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(&key.PublicKey, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("the VAPID signature does not verify")
	}
}

func TestAGoneSubscriptionSaysSo(t *testing.T) {
	_, keyPEM := vapidKey(t)
	browser, _ := ecdh.P256().GenerateKey(rand.Reader)
	for status, want := range map[int]error{http.StatusGone: delivery.ErrPushGone, http.StatusNotFound: delivery.ErrPushGone} {
		push := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		s, _ := webpush.New(keyPEM, "https://chat.example.org")
		sub := delivery.Subscription{Endpoint: push.URL, P256dh: browser.PublicKey().Bytes(), Auth: make([]byte, 16)}
		err := s.Through(push.Client()).Send(t.Context(), sub, []byte("{}"))
		if !errors.Is(err, want) {
			t.Errorf("%d: %v", status, err)
		}
		push.Close()
	}
}

func TestKeyAndSubjectAreChecked(t *testing.T) {
	_, keyPEM := vapidKey(t)
	if _, err := webpush.New([]byte("nonsense"), "mailto:a@example.org"); err == nil {
		t.Error("accepted a key that is no PEM")
	}
	if _, err := webpush.New(keyPEM, "http://example.org"); err == nil {
		t.Error("accepted an http subject")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestTheAudienceIsTheOriginWithoutTheDefaultPort(t *testing.T) {
	for endpoint, want := range map[string]string{
		"https://fcm.googleapis.com:443/fcm/send/x": "https://fcm.googleapis.com",
		"https://fcm.googleapis.com/fcm/send/x":     "https://fcm.googleapis.com",
		"https://127.0.0.1:8443/push":               "https://127.0.0.1:8443",
	} {
		u, err := url.Parse(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		if got := webpush.Audience(u); got != want {
			t.Errorf("%s: aud %s, want %s", endpoint, got, want)
		}
	}
}

// A push service that cannot be reached fails without the endpoint, a
// secret address, in the error that ends up in the log.
func TestAFailedSendKeepsTheEndpointOutOfTheError(t *testing.T) {
	_, keyPEM := vapidKey(t)
	browser, _ := ecdh.P256().GenerateKey(rand.Reader)
	s, _ := webpush.New(keyPEM, "https://chat.example.org")
	sub := delivery.Subscription{Endpoint: "https://127.0.0.1:1/secret-endpoint-token", P256dh: browser.PublicKey().Bytes(), Auth: make([]byte, 16)}
	err := s.Through(http.DefaultClient).Send(t.Context(), sub, []byte("{}"))
	if err == nil || strings.Contains(err.Error(), "secret-endpoint-token") {
		t.Fatalf("error %v", err)
	}
}
