// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"strings"
	"testing"
)

// propose_entries resolves the channel and hands the entries to
// proposeChannelEntries, linked to their messages.
func TestProposeEntriesProposesInTheNamedChannel(t *testing.T) {
	const channel = "0199a5a4-0000-7000-8000-000000000001"
	var sent map[string]any
	api := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/channels/" + channel:
			_, _ = io.WriteString(w, `{"id":"`+channel+`","kind":"public","name":"general","topic":"","encrypted":false,`+
				`"createdBy":"0199a5a4-0000-7000-8000-000000000002","createdAt":"2026-11-01T10:00:00Z","archived":false}`)
		case "/api/v1/channels/" + channel + "/entries":
			if err := json.UnmarshalRead(r.Body, &sent); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"items":[{"id":"0199a5a4-0000-7000-8000-000000000020","channelId":"`+channel+`","kind":"decision",`+
				`"state":"proposed","text":"We ship Friday","messageId":"0199a5a4-0000-7000-8000-000000000010","closed":false,`+
				`"createdAt":"2026-11-28T10:00:00Z","updatedAt":"2026-11-28T10:00:00Z"}]}`)
		default:
			http.NotFound(w, r)
		}
	}
	res := rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "propose_entries", "arguments": map[string]any{
		"conversation": channel,
		"entries":      []any{map[string]any{"kind": "decision", "text": "We ship Friday", "message": "0199a5a4-0000-7000-8000-000000000010"}},
	}})
	got := answer(res)
	entries, _ := sent["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["messageId"] != "0199a5a4-0000-7000-8000-000000000010" {
		t.Fatalf("sent %v", sent)
	}
	if ids, _ := got["ids"].([]any); len(ids) != 1 || got["conversation"] != "#general" {
		t.Errorf("answer %v", got)
	}
}

// An entry's kind is one of its values, which the schema's description
// names (an enum there would refuse what the last release's schema took,
// ADR 0033); another is refused and named before anything is proposed.
func TestProposeEntriesRefusesAnUnknownKind(t *testing.T) {
	entries, _ := inputSchemaOf(t, "propose_entries")["properties"].(map[string]any)["entries"].(map[string]any)
	kind, _ := entries["items"].(map[string]any)["properties"].(map[string]any)["kind"].(map[string]any)
	if got, _ := kind["description"].(string); got != "One of decision, question or actionItem" {
		t.Errorf("kind %v", kind)
	}
	proposed := 0
	api := func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/entries") {
			proposed++
		}
		http.NotFound(w, r)
	}
	res := rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "propose_entries", "arguments": map[string]any{
		"conversation": "0199a5a4-0000-7000-8000-000000000001",
		"entries":      []any{map[string]any{"kind": "todo", "text": "Ship it", "message": "0199a5a4-0000-7000-8000-000000000010"}},
	}})
	if got := answer(res); proposed != 0 || !strings.Contains(got["error"].(string), "kind") {
		t.Errorf("%v, proposed %d times", got, proposed)
	}
}
