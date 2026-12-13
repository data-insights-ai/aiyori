// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"strings"
	"testing"
)

const callChannel = "0199a5a4-0000-7000-8000-000000000001"

// meetAPI answers the channel and createMeetingCall, which answers with
// status; body gets what start_call sent.
func meetAPI(status int, body *map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/channels/"+callChannel+"/meeting-calls":
			_ = json.UnmarshalRead(r.Body, body)
			if status != http.StatusCreated {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"type":"about:blank","title":"connect your account at the meeting tool first","status":409}`)
				return
			}
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"tool":"google","joinUrl":"https://meet.google.com/abc-defg-hij","code":"abc-defg-hij","title":"Weekly",`+
				`"channelId":"`+callChannel+`","messageId":"0199a5a4-0000-7000-8000-000000000020","startedAt":"2026-12-01T10:00:00Z"}`)
		case r.URL.Path == "/api/v1/channels/"+callChannel:
			_, _ = io.WriteString(w, `{"id":"`+callChannel+`","kind":"public","name":"general","topic":"","encrypted":false,`+
				`"createdBy":"0199a5a4-0000-7000-8000-000000000002","createdAt":"2026-11-01T10:00:00Z","archived":false}`)
		default:
			http.NotFound(w, r)
		}
	}
}

func TestStartCallCreatesTheCallWhereItIsAsked(t *testing.T) {
	var sent map[string]any
	res := rpc(t, catalog(t), meetAPI(http.StatusCreated, &sent), nil, "tools/call",
		map[string]any{"name": "start_call", "arguments": map[string]any{"to": callChannel, "title": "Weekly"}})
	got := answer(res)
	if got["join"] != "https://meet.google.com/abc-defg-hij" || got["conversation"] != "#general" || sent["title"] != "Weekly" {
		t.Errorf("sent %v, answered %v", sent, got)
	}
	if _, thread := sent["threadRootId"]; thread {
		t.Errorf("a thread was sent: %v", sent)
	}
}

func TestStartCallWithoutAConnectionSaysToConnect(t *testing.T) {
	var sent map[string]any
	res := rpc(t, catalog(t), meetAPI(http.StatusConflict, &sent), nil, "tools/call",
		map[string]any{"name": "start_call", "arguments": map[string]any{"to": callChannel}})
	text := strings.ToLower(string(must(json.Marshal(res))))
	if !strings.Contains(text, "connect your account") || !strings.Contains(text, `"iserror":true`) {
		t.Errorf("answer: %s", text)
	}
}

// call_api with the caller's idempotency_key sends the operation, when it
// takes an Idempotency-Key, a key derived from it, so a retry of the call
// does it once.
func TestCallAPIPassesTheCallersKey(t *testing.T) {
	var key string
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("Idempotency-Key")
		w.WriteHeader(http.StatusNoContent)
	})
	rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "call_api", "arguments": map[string]any{
		"operation": "markChannelRead", "arguments": map[string]any{"channelId": callChannel}, "idempotency_key": "read-1"}})
	if key != "read-1/markChannelRead" {
		t.Errorf("Idempotency-Key %q", key)
	}
}
