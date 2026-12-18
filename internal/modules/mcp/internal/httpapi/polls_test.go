// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	pollChannel = "0199a5a4-0000-7000-8000-000000000001"
	pollThread  = "0199a5a4-0000-7000-8000-000000000010"
	pollMessage = "0199a5a4-0000-7000-8000-000000000020"
)

// pollAPI is the API create_poll calls: the thread's message, the
// channel, and postMessage, which keeps each poll it posts and answers a
// request whose Idempotency-Key it saw as the first time.
type pollAPI struct {
	mu    sync.Mutex
	sent  []map[string]any
	keys  map[string]bool
	posts int
}

func (a *pollAPI) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/api/v1/messages/" + pollThread:
		_, _ = io.WriteString(w, `{"id":"`+pollThread+`","channelId":"`+pollChannel+`","authorId":"0199a5a4-0000-7000-8000-000000000002",`+
			`"markdown":"Plans","createdAt":"2026-11-28T10:00:00Z","replyCount":0,"reactions":[]}`)
	case "/api/v1/channels/" + pollChannel:
		_, _ = io.WriteString(w, `{"id":"`+pollChannel+`","kind":"public","name":"general","topic":"","encrypted":false,`+
			`"createdBy":"0199a5a4-0000-7000-8000-000000000002","createdAt":"2026-11-01T10:00:00Z","archived":false}`)
	case "/api/v1/channels/" + pollChannel + "/messages":
		var body map[string]any
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		a.mu.Lock()
		if key := r.Header.Get("Idempotency-Key"); key == "" || !a.keys[key] {
			a.sent, a.posts = append(a.sent, body), a.posts+1
			if key != "" {
				a.keys[key] = true
			}
		}
		a.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"`+pollMessage+`","channelId":"`+pollChannel+`","threadRootId":"`+pollThread+`",`+
			`"authorId":"0199a5a4-0000-7000-8000-000000000002","markdown":"Lunch?","createdAt":"2026-11-28T10:00:00Z","replyCount":0,"reactions":[]}`)
	default:
		http.NotFound(w, r)
	}
}

func newPollAPI() *pollAPI { return &pollAPI{keys: map[string]bool{}} }

// create_poll resolves the conversation and posts the poll through
// postMessage, its question as the text and its modes as given.
func TestCreatePollPostsThePollInTheNamedConversation(t *testing.T) {
	api := newPollAPI()
	res := rpc(t, catalog(t), api.serve, nil, "tools/call", map[string]any{"name": "create_poll", "arguments": map[string]any{
		"thread": pollThread, "question": "Lunch?", "options": []any{"Pizza", "Sushi"},
		"choice": "multiple", "votes": "final", "closesAt": "2026-11-29T12:00:00Z",
	}})
	got := answer(res)
	if len(api.sent) != 1 {
		t.Fatalf("%d posts: %v", len(api.sent), got)
	}
	sent := api.sent[0]
	poll, _ := sent["poll"].(map[string]any)
	options, _ := poll["options"].([]any)
	if sent["markdown"] != "Lunch?" || sent["threadRootId"] != pollThread || poll["multiple"] != true || poll["votes"] != "final" ||
		poll["closesAt"] != "2026-11-29T12:00:00Z" || !slices.Equal(options, []any{"Pizza", "Sushi"}) || poll["remindAt"] != nil {
		t.Fatalf("sent %v", sent)
	}
	if got["id"] != pollMessage || got["conversation"] != "#general" {
		t.Errorf("answer %v", got)
	}
}

// A mode outside its values is refused and named before anything is
// posted, never read as the default.
func TestCreatePollRefusesAnUnknownMode(t *testing.T) {
	for field, value := range map[string]string{"choice": "several", "votes": "secret", "ballot": "sealed"} {
		api := newPollAPI()
		res := rpc(t, catalog(t), api.serve, nil, "tools/call", map[string]any{"name": "create_poll", "arguments": map[string]any{
			"to": pollChannel, "question": "Lunch?", "options": []any{"Pizza", "Sushi"}, field: value,
		}})
		if got := answer(res); api.posts != 0 || !strings.Contains(got["error"].(string), field) {
			t.Errorf("%s=%s: %v, %d posts", field, value, got, api.posts)
		}
	}
}

// A retried call with the caller's idempotency_key posts one poll.
func TestARetriedCreatePollPostsOnce(t *testing.T) {
	api := newPollAPI()
	call := map[string]any{"name": "create_poll", "arguments": map[string]any{
		"to": pollChannel, "question": "Lunch?", "options": []any{"Pizza", "Sushi"}, "idempotency_key": "lunch-1",
	}}
	first := answer(rpc(t, catalog(t), api.serve, nil, "tools/call", call))
	again := answer(rpc(t, catalog(t), api.serve, nil, "tools/call", call))
	if api.posts != 1 || first["id"] != pollMessage || again["id"] != pollMessage {
		t.Errorf("%d posts; %v, %v", api.posts, first, again)
	}
}

// create_poll offers each mode's values and the poll's limits, as the
// assistants' tool of the same name does.
func TestCreatePollsSchemaListsItsValues(t *testing.T) {
	schema := inputSchemaOf(t, "create_poll")
	props, _ := schema["properties"].(map[string]any)
	for field, want := range map[string][]any{"choice": {"single", "multiple"}, "votes": {"changeable", "final"}, "ballot": {"open", "anonymous"}} {
		p, _ := props[field].(map[string]any)
		if got, _ := p["enum"].([]any); !slices.Equal(got, want) {
			t.Errorf("%s: %v", field, p)
		}
	}
	options, _ := props["options"].(map[string]any)
	items, _ := options["items"].(map[string]any)
	if options["maxItems"] != float64(20) || items["maxLength"] != float64(80) {
		t.Errorf("options %v", options)
	}
	if _, ok := props["idempotency_key"]; !ok {
		t.Errorf("no idempotency_key: %v", props)
	}
}

// inputSchemaOf is a listed tool's input schema.
func inputSchemaOf(t *testing.T, name string) map[string]any {
	t.Helper()
	res := rpc(t, catalog(t), func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, nil, "tools/list", map[string]any{})
	listed, _ := res["tools"].([]any)
	for _, raw := range listed {
		tool, _ := raw.(map[string]any)
		if tool["name"] == name {
			schema, _ := tool["inputSchema"].(map[string]any)
			return schema
		}
	}
	t.Fatalf("%s is not listed", name)
	return nil
}
