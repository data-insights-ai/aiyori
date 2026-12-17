// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"cmp"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// A signed route's request that verified is still held to its entry in
// the contract, as an operation is: its body's fields, required ones and
// their lengths, and its headers' lengths; what breaks them is 400 naming
// the rule, and the handler never sees it.
func TestASignedRouteIsHeldToItsEntryInTheContract(t *testing.T) {
	t.Parallel()
	checks, err := signedChecks()
	if err != nil {
		t.Fatal(err)
	}
	reached := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	core, err := problemsOf(nil)
	if err != nil {
		t.Fatal(err)
	}
	problem := problemWriter(slog.New(slog.DiscardHandler), core)
	share := `{"shareId":"0195f0a0-0000-7000-8000-000000000000","event":"{}"}`
	stamped := func(timestamp, signature string) map[string]string {
		return map[string]string{"X-Aiyori-Timestamp": timestamp, "X-Aiyori-Signature": signature}
	}
	signed := stamped("1", "sha256=00")
	for _, c := range []struct {
		name, id, body string
		// param is the path's parameter; an id when empty.
		param   string
		headers map[string]string
		want    int
		rule    string
	}{
		{"a share event", "receiveChannelShareEvent", share, "", signed, http.StatusNoContent, ""},
		{"a share event over its cap", "receiveChannelShareEvent",
			`{"shareId":"0195f0a0-0000-7000-8000-000000000000","event":"` + strings.Repeat("a", 250001) + `"}`, "",
			signed, http.StatusBadRequest, "event: maxLength 250000"},
		{"a share event's long timestamp", "receiveChannelShareEvent", share, "",
			stamped(strings.Repeat("1", 21), "sha256=00"), http.StatusBadRequest, "maxLength 20"},
		{"a share event's long signature", "receiveChannelShareEvent", share, "", stamped("1", strings.Repeat("a", 101)), http.StatusBadRequest, "maxLength 100"},
		{"a share event without its share", "receiveChannelShareEvent", `{"event":"{}"}`, "", signed, http.StatusBadRequest, "shareId"},
		{"a Zoom event", "receiveMeetingEvent", `{"event":"meeting.started"}`, "zoom", nil, http.StatusNoContent, ""},
		{"a Google push", "receiveMeetingEvent", `{"message":{"messageId":"1"}}`, "google", nil, http.StatusNoContent, ""},
		{"neither a Zoom event nor a push", "receiveMeetingEvent", `{"payload":{}}`, "zoom", nil, http.StatusBadRequest, "body: anyOf"},
		{"a tool that is none", "receiveMeetingEvent", `{"event":"meeting.started"}`, "teams", nil, http.StatusBadRequest, "tool"},
		{"a Zoom event with a long event", "receiveMeetingEvent", `{"event":"` + strings.Repeat("a", 129) + `"}`, "zoom", nil, http.StatusBadRequest, "body: anyOf"},
		{"a webhook's long token", "postWebhookMessage", `{"markdown":"hi"}`, "",
			map[string]string{"X-Aiyori-Token": strings.Repeat("a", 129)}, http.StatusBadRequest, "maxLength 128"},
		{"a webhook's message of a form", "postWebhookMessage", `{"markdown":"hi"}`, "",
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, http.StatusNoContent, ""},
	} {
		pattern := signedPattern(t, c.id)
		h, err := checks.signed(pattern, func(*http.Request) error { return nil }, reached, problem)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		mux := http.NewServeMux()
		mux.Handle(pattern, h)
		path := endpointPath(t, c.id, cmp.Or(c.param, "0195f0a0-0000-7000-8000-000000000001"))
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		for k, v := range c.headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != c.want || !strings.Contains(w.Body.String(), c.rule) {
			t.Errorf("%s: %d %s, want %d naming %q", c.name, w.Code, w.Body, c.want, c.rule)
		}
	}
}

// signedPattern is the route pattern of the signed endpoint id.
func signedPattern(t *testing.T, id string) string {
	t.Helper()
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range api.Endpoints(spec) {
		if e.Extensions["operationId"] == id {
			return e.Pattern()
		}
	}
	t.Fatalf("the contract has no endpoint %s", id)
	return ""
}
