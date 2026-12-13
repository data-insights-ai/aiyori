// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package openai_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/internal/openai"
)

func noHosts(context.Context, string, int) (bool, error) { return false, nil }

// service stands for an OpenAI-compatible service: it answers with
// answer and keeps what the request carried.
func service(t *testing.T, status int, answer string, seen *http.Request, form map[string]string) (*httptest.Server, *openai.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = *r
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
		}
		for name, values := range r.MultipartForm.Value {
			form[name] = values[0]
		}
		if f, h, err := r.FormFile("file"); err == nil {
			body, _ := io.ReadAll(f)
			form["file"] = h.Filename + " " + h.Header.Get("Content-Type") + " " + string(body)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	c := egress.New(noHosts, egress.WithAnyAddress(), egress.WithRoots(roots))
	return srv, openai.New(c.Transcriptions(egress.RequestTimeout))
}

func request(base, key string) dictation.Request {
	return dictation.Request{
		BaseURL: base, Key: key, Model: "whisper-1", Language: "de", Audio: []byte("OggS audio"),
		Format: dictation.Format{Ext: "ogg", ContentType: "audio/ogg"},
	}
}

// The request is OpenAI's: the file named after its format, the model,
// the language and json, the key as a bearer token, nothing about who
// speaks.
func TestATranscriptionIsTheOpenAIRequest(t *testing.T) {
	var seen http.Request
	form := map[string]string{}
	srv, c := service(t, http.StatusOK, `{"text":"Hallo zusammen"}`, &seen, form)
	text, err := c.Transcribe(t.Context(), request(srv.URL+"/v1", "sk-test"))
	if err != nil || text != "Hallo zusammen" {
		t.Fatalf("%q, %v", text, err)
	}
	if seen.Method != http.MethodPost || seen.URL.Path != "/v1/audio/transcriptions" || seen.Header.Get("Authorization") != "Bearer sk-test" ||
		seen.Header.Get("Cookie") != "" || !strings.HasPrefix(seen.Header.Get("User-Agent"), "Aiyori/") {
		t.Errorf("request %s %s %v", seen.Method, seen.URL, seen.Header)
	}
	want := map[string]string{"model": "whisper-1", "language": "de", "response_format": "json", "file": "recording.ogg audio/ogg OggS audio"}
	for k, v := range want {
		if form[k] != v {
			t.Errorf("%s = %q, want %q", k, form[k], v)
		}
	}
}

// A service of one's own may take no key: then no Authorization goes.
func TestWithoutAKeyNoAuthorizationGoes(t *testing.T) {
	var seen http.Request
	srv, c := service(t, http.StatusOK, `{"text":"hi"}`, &seen, map[string]string{})
	if _, err := c.Transcribe(t.Context(), request(srv.URL, "")); err != nil {
		t.Fatal(err)
	}
	if _, ok := seen.Header["Authorization"]; ok {
		t.Error("an empty key was sent")
	}
}

// A failed call names the status, never the answer, which could repeat
// what was said.
func TestAFailureNamesTheStatusOnly(t *testing.T) {
	var seen http.Request
	srv, c := service(t, http.StatusBadRequest, `{"error":"secret words"}`, &seen, map[string]string{})
	_, err := c.Transcribe(t.Context(), request(srv.URL, "sk-test"))
	if err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "400") {
		t.Errorf("error %v", err)
	}
	srv, c = service(t, http.StatusOK, `not json`, &seen, map[string]string{})
	if _, err := c.Transcribe(t.Context(), request(srv.URL, "")); err == nil || strings.Contains(err.Error(), "not json") {
		t.Errorf("no JSON: %v", err)
	}
}

// The egress guard refuses a private address that is not listed.
func TestAnAddressInsideIsRefused(t *testing.T) {
	c := openai.New(egress.New(noHosts).Transcriptions(egress.RequestTimeout))
	if _, err := c.Transcribe(t.Context(), request("http://127.0.0.1:9", "")); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("%v, want ErrBlocked", err)
	}
}
