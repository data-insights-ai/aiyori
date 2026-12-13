// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package zoom_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/zoom"
)

var app = meetings.Credentials{ClientID: "client", ClientSecret: "secret"}

// fakeZoom answers as Zoom does for one user with one meeting; transcript
// says what the meeting's recordings hold.
func fakeZoom(t *testing.T, transcript string) (*zoom.Client, *httptest.Server, *string) {
	t.Helper()
	var srv *httptest.Server
	var verifier string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := r.BasicAuth()
		if id != app.ClientID || secret != app.ClientSecret || r.FormValue("code") == "bad" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.FormValue("grant_type") == "authorization_code" {
			if verifier = r.FormValue("code_verifier"); verifier == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh-2","expires_in":3600}`)
	})
	mux.HandleFunc("GET /v2/users/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, `{"id":"host-1","account_id":"acct"}`)
	})
	mux.HandleFunc("GET /v2/meetings/{id}/recordings", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "85746065432" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		files := ""
		switch transcript {
		case "ready":
			files = `{"file_type":"MP4","status":"completed"},{"file_type":"TRANSCRIPT","status":"completed","download_url":"` + srv.URL + `/rec/download/t1"}`
		case "elsewhere":
			files = `{"file_type":"TRANSCRIPT","status":"completed","download_url":"https://evil.example/t1"}`
		case "processing":
			files = `{"file_type":"TRANSCRIPT","status":"processing"}`
		}
		_, _ = fmt.Fprintf(w, `{"id":85746065432,"uuid":"inst==","topic":"Weekly","start_time":"2026-11-27T09:00:00Z","duration":30,"recording_files":[%s]}`, files)
	})
	mux.HandleFunc("GET /rec/download/t1", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, "WEBVTT\n\n1\n00:00:01.000 --> 00:00:03.000\nAlice: Hello\n")
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	h := egress.New(func(context.Context, string, int) (bool, error) { return false, nil }, egress.WithAnyAddress(), egress.WithRoots(rootsOf(srv))).Meetings()
	return zoom.New(h, zoom.WithBase(srv.URL, srv.URL+"/v2")), srv, &verifier
}

func TestASignInAsksForPKCEAndExchangesTheCodeWithTheAppsCredentials(t *testing.T) {
	c, srv, verifier := fakeZoom(t, "ready")
	connector, err := oauth2.NewConnector(oauth2.NewMemoryStateStore(), oauth2.WithConnectorHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	provider := c.OAuth(app, "https://chat.example.org/meetings/callback")
	raw, err := connector.Start(t.Context(), oauth2.ConnectStart{Provider: provider, Binding: "session"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if !strings.HasPrefix(raw, srv.URL+"/oauth/authorize?") || q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "client" {
		t.Errorf("authorize URL %s", raw)
	}
	resolve := func(context.Context, string) (oauth2.Provider, error) { return provider, nil }
	done, err := connector.Finish(t.Context(), "session", oauth2.Answer{State: q.Get("state"), Code: "code", Iss: "https://zoom.us"}, resolve)
	if err != nil || done.Token.AccessToken != "access" || done.Token.RefreshToken != "refresh-2" || done.Token.Expiry.IsZero() {
		t.Fatalf("%+v %v", done, err)
	}
	sum := sha256.Sum256([]byte(*verifier))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != q.Get("code_challenge") {
		t.Error("the code was exchanged without the sign-in's verifier")
	}
	if user, err := c.User(t.Context(), "access"); err != nil || user != "host-1" {
		t.Errorf("user %q %v", user, err)
	}
	if _, err := c.User(t.Context(), "stale"); !errors.Is(err, meetings.ErrGrantRefused) {
		t.Errorf("a stale token: %v", err)
	}
}

func TestATranscriptIsDownloadedFromZoomOnly(t *testing.T) {
	c, _, _ := fakeZoom(t, "ready")
	got, err := c.Transcript(t.Context(), "access", "85746065432")
	if err != nil || got.Meeting != "85746065432" || got.Instance != "inst==" || got.Topic != "Weekly" || got.Minutes != 30 ||
		!strings.Contains(string(got.VTT), "Alice: Hello") {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := c.Transcript(t.Context(), "access", "1"); !errors.Is(err, meetings.ErrNoTranscript) {
		t.Errorf("another meeting: %v", err)
	}
	elsewhere, _, _ := fakeZoom(t, "elsewhere")
	if _, err := elsewhere.Transcript(t.Context(), "access", "85746065432"); !errors.Is(err, meetings.ErrNoTranscript) {
		t.Errorf("a download URL off Zoom: %v, want the token kept home", err)
	}
	processing, _, _ := fakeZoom(t, "processing")
	if _, err := processing.Transcript(t.Context(), "access", "85746065432"); !errors.Is(err, meetings.ErrTranscriptPending) {
		t.Errorf("a transcript in the making: %v", err)
	}
}

func signed(secret, body string, at time.Time) meetings.SignedEvent {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + ts + ":" + body))
	h := http.Header{}
	h.Set(zoom.TimestampHeader, ts)
	h.Set(zoom.SignatureHeader, "v0="+hex.EncodeToString(mac.Sum(nil)))
	return meetings.SignedEvent{Header: h, Body: []byte(body)}
}

func TestAnEventCountsOnlyWhenItsSignatureAndTimeVerify(t *testing.T) {
	c, _, _ := fakeZoom(t, "ready")
	now := time.Now()
	body := `{"event":"recording.transcript_completed","payload":{"object":{"id":85746065432,"uuid":"inst==","host_id":"host-1"}}}`
	if err := c.Verify("wh", signed("wh", body, now), now); err != nil {
		t.Fatal(err)
	}
	ev, err := c.Event("wh", []byte(body))
	if err != nil || !ev.Ready || ev.HostID != "host-1" || ev.Meeting != "85746065432" || ev.Instance != "inst==" {
		t.Fatalf("%+v %v", ev, err)
	}
	for name, e := range map[string]meetings.SignedEvent{
		"another secret": signed("other", body, now),
		"too old":        signed("wh", body, now.Add(-6*time.Minute)),
		"changed body":   {Header: signed("wh", body, now).Header, Body: []byte(body + " ")},
	} {
		if err := c.Verify("wh", e, now); !errors.Is(err, egress.ErrBadSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	validation := `{"event":"endpoint.url_validation","payload":{"plainToken":"abc"}}`
	ev, err = c.Event("wh", []byte(validation))
	var answer map[string]string
	if err != nil || json.Unmarshal(ev.Answer, &answer) != nil || answer["plainToken"] != "abc" {
		t.Fatalf("%s %v", ev.Answer, err)
	}
	mac := hmac.New(sha256.New, []byte("wh"))
	mac.Write([]byte("abc"))
	if answer["encryptedToken"] != hex.EncodeToString(mac.Sum(nil)) {
		t.Errorf("encrypted token %q", answer["encryptedToken"])
	}
}

func rootsOf(srv *httptest.Server) *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return pool
}

// An answer naming another issuer than Zoom is refused before the code
// goes anywhere (RFC 9207); one naming none is taken, since only Zoom's
// OpenID discovery announces iss.
func TestASignInAnswerNamingAnotherIssuerIsRefused(t *testing.T) {
	c, srv, _ := fakeZoom(t, "ready")
	connector, err := oauth2.NewConnector(oauth2.NewMemoryStateStore(), oauth2.WithConnectorHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	provider := c.OAuth(app, "https://chat.example.org/meetings/callback")
	resolve := func(context.Context, string) (oauth2.Provider, error) { return provider, nil }
	for iss, refused := range map[string]bool{"https://evil.example": true, "": false} {
		raw, err := connector.Start(t.Context(), oauth2.ConnectStart{Provider: provider, Binding: "session"})
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(raw)
		_, err = connector.Finish(t.Context(), "session", oauth2.Answer{State: u.Query().Get("state"), Code: "code", Iss: iss}, resolve)
		if errors.Is(err, oauth2.ErrIssuerMismatch) != refused {
			t.Errorf("iss %q: %v", iss, err)
		}
	}
}
