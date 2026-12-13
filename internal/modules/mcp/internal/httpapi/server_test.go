// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi/tools"
)

type callerKey struct{}

// scopesKey carries the fake key's scopes; nil allows everything.
type scopesKey struct{}

func fakeAllows(ctx context.Context, t httpapi.Tool) bool {
	scopes, _ := ctx.Value(scopesKey{}).([]string)
	return scopes == nil || slices.Contains(scopes, t.Scope)
}

// rpc serves the endpoint over api and sends one JSON-RPC request with
// the key's scopes; it returns the decoded result.
func rpc(t *testing.T, catalog []httpapi.Tool, api http.HandlerFunc, scopes []string, method string, params any) map[string]any {
	t.Helper()
	return rpcWith(t, httpapi.Settings{MaxAnswer: 1 << 10, MaxFile: 1 << 10, MaxCalls: 20}, catalog, api, scopes, method, params)
}

// rpcWith is rpc with the endpoint's bounds.
func rpcWith(t *testing.T, s httpapi.Settings, catalog []httpapi.Tool, api http.HandlerFunc, scopes []string, method string, params any) map[string]any {
	t.Helper()
	s.Version, s.Tasks, s.Allows, s.MaxTransfers, s.MaxRequest = "test", tools.All(acmeTools), fakeAllows, 1, 1<<20
	s.InsufficientScope = func([]string) string { return `Bearer error="insufficient_scope"` }
	h, err := httpapi.New(catalog, api, s)
	if err != nil {
		t.Fatal(err)
	}
	raw := must(json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}))
	ctx := context.WithValue(context.WithValue(t.Context(), callerKey{}, "ada"), scopesKey{}, scopes)
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/mcp", bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	apitest.Validated(t, h, "/api/v1").ServeHTTP(w, r)
	var out struct {
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Result == nil {
		t.Fatalf("%s: %d %s: %v", method, w.Code, w.Body, err)
	}
	return out.Result
}

// callAPI calls call_api over api and returns its structured result.
func callAPI(t *testing.T, api http.HandlerFunc, op string, args map[string]any) map[string]any {
	t.Helper()
	res := rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "call_api", "arguments": map[string]any{"operation": op, "arguments": args}})
	return answer(res)
}

// A call is the operation's own request: path, query, body, and the
// caller's context.
func TestCallAPIIsTheOperationsRequest(t *testing.T) {
	var seen *http.Request
	var body []byte
	api := func(w http.ResponseWriter, r *http.Request) {
		seen, body = r, must(io.ReadAll(r.Body))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"m1"}`)
	}
	channel := "0199a5a4-0000-7000-8000-000000000001"
	got := callAPI(t, api, "postMessage", map[string]any{"channelId": channel, "body": map[string]any{"markdown": "hi"}})
	if got["status"] != 201.0 || got["body"].(map[string]any)["id"] != "m1" {
		t.Errorf("result: %v", got)
	}
	if seen.Method != http.MethodPost || seen.URL.Path != "/api/v1/channels/"+channel+"/messages" || string(body) != `{"markdown":"hi"}` ||
		seen.Header.Get("Content-Type") != "application/json" || seen.Context().Value(callerKey{}) != "ada" {
		t.Errorf("request: %s %s %s %v", seen.Method, seen.URL, body, seen.Context().Value(callerKey{}))
	}
	callAPI(t, api, "listAvailability", map[string]any{"userIds": []any{"0199a5a4-0000-7000-8000-000000000002", "0199a5a4-0000-7000-8000-000000000003"}})
	if ids := seen.URL.Query()["userIds"]; len(ids) != 2 {
		t.Errorf("an array query: %s", seen.URL)
	}
	callAPI(t, api, "uploadAttachment", map[string]any{"channelId": channel, "name": "a b.bin", "content": base64.StdEncoding.EncodeToString([]byte{0, 1, 2})})
	if seen.URL.Query().Get("name") != "a b.bin" || !bytes.Equal(body, []byte{0, 1, 2}) || seen.Header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("an upload: %s %v", seen.URL, body)
	}
	for op, args := range map[string]map[string]any{
		"uploadAttachment": {"channelId": channel, "name": "x", "content": "%%"},
		"noSuchOperation":  nil,
		"getMessage":       {},
	} {
		if bad := callAPI(t, api, op, args); bad["error"] == nil {
			t.Errorf("%s %v: %v, want an error", op, args, bad)
		}
	}
}

func TestAnAnswerKeepsItsType(t *testing.T) {
	answer := func(contentType, disposition, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			if disposition != "" {
				w.Header().Set("Content-Disposition", disposition)
			}
			_, _ = io.WriteString(w, body)
		}
	}
	cases := map[string]struct {
		api  http.HandlerFunc
		want map[string]any
	}{
		"problem": {answer("application/problem+json", "", `{"status":403,"detail":"needs chat:write"}`),
			map[string]any{"status": 200.0, "contentType": "application/problem+json", "body": map[string]any{"status": 403.0, "detail": "needs chat:write"}}},
		"text": {answer("text/csv; charset=utf-8", `attachment; filename="audit.csv"`, "a,b\n"),
			map[string]any{"status": 200.0, "contentType": "text/csv; charset=utf-8", "text": "a,b\n", "fileName": "audit.csv"}},
		"file": {answer("image/png", `inline; filename="p.png"`, "\x89PNG"),
			map[string]any{
				"status": 200.0, "contentType": "image/png", "file": true,
				"content": base64.StdEncoding.EncodeToString([]byte("\x89PNG")), "fileName": "p.png",
			}},
		"nothing": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, map[string]any{"status": 204.0}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := callAPI(t, c.api, "getAttachmentContent", map[string]any{"attachmentId": "0199a5a4-0000-7000-8000-000000000001"})
			if a, b := must(json.Marshal(got, json.Deterministic(true))), must(json.Marshal(c.want, json.Deterministic(true))); !bytes.Equal(a, b) {
				t.Errorf("%s, want %s", a, b)
			}
		})
	}
}

func TestAnAnswerOverTheLimitIsRefused(t *testing.T) {
	got := callAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, 2<<10))
	}, "getAttachmentContent", map[string]any{"attachmentId": "0199a5a4-0000-7000-8000-000000000001"})
	if msg, _ := got["error"].(string); !strings.Contains(msg, "over HTTP") {
		t.Errorf("%v", got)
	}
}

// tools/list shows the tools whose operations the key may call, with
// their hints; call_api and describe_api are everyone's.
func TestTheListShowsWhatTheKeyMayCall(t *testing.T) {
	names := func(scopes []string) map[string]map[string]any {
		res := rpc(t, catalog(t), func(http.ResponseWriter, *http.Request) {}, scopes, "tools/list", map[string]any{})
		out := map[string]map[string]any{}
		for _, item := range res["tools"].([]any) {
			tool := item.(map[string]any)
			out[tool["name"].(string)] = tool
		}
		return out
	}
	all := names(nil)
	for _, name := range []string{"catch_up", "read_conversation", "send_message", "find_person", "set_status", "describe_api", "call_api"} {
		if all[name] == nil {
			t.Errorf("%s is not listed to a key with every scope", name)
		}
	}
	if all["schedule_message"] == nil || all["remind_me"] == nil || all["postMessage"] != nil || all["search_messages"] == nil {
		t.Error("an operation is listed as a tool, or a task tool of the contract is not")
	}
	hints := all["delete_message"]["annotations"].(map[string]any)
	if hints["destructiveHint"] != true || hints["readOnlyHint"] != false || all["delete_message"]["title"] != "Delete a message" {
		t.Errorf("delete_message: %v", all["delete_message"])
	}
	if all["read_thread"]["annotations"].(map[string]any)["readOnlyHint"] != true {
		t.Errorf("read_thread: %v", all["read_thread"])
	}
	reader := names([]string{identity.ScopeChatRead})
	if reader["read_conversation"] == nil || reader["send_message"] != nil || reader["find_person"] != nil || reader["call_api"] == nil {
		t.Errorf("a key with chat:read sees %v", slices.Sorted(func(yield func(string) bool) {
			for n := range reader {
				if !yield(n) {
					return
				}
			}
		}))
	}
}

// describe_api lists only what the key may call.
func TestDescribeAPIShowsWhatTheKeyMayCall(t *testing.T) {
	describe := func(scopes []string, args map[string]any) map[string]any {
		res := rpc(t, catalog(t), func(http.ResponseWriter, *http.Request) {}, scopes, "tools/call", map[string]any{"name": "describe_api", "arguments": args})
		return answer(res)
	}
	tags := describe([]string{identity.ScopeChatRead}, map[string]any{})["tags"].([]any)
	if len(tags) != 1 || tags[0].(map[string]any)["tag"] != "chat" {
		t.Errorf("tags for chat:read: %v", tags)
	}
	op := describe(nil, map[string]any{"operation": "postMessage"})
	if op["input_schema"] == nil || !strings.Contains(op["description"].(string), identity.ScopeChatWrite) {
		t.Errorf("postMessage: %v", op)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// answer is what a tool result says: its structured content, else the
// JSON of its first text item; a tool error's text is under "error".
func answer(res map[string]any) map[string]any {
	if structured, ok := res["structuredContent"].(map[string]any); ok {
		return structured
	}
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		return map[string]any{}
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	out := map[string]any{}
	_ = json.Unmarshal([]byte(text), &out) // a tool error's text may be plain
	if res["isError"] == true {
		out["error"] = text
	}
	if len(content) > 1 {
		out["content"] = fileBytes(content[1].(map[string]any))
	}
	return out
}

// fileBytes is a file item's bytes as the JSON carries them, in base64.
func fileBytes(item map[string]any) any {
	if resource, ok := item["resource"].(map[string]any); ok {
		return cmp.Or(resource["blob"], resource["text"])
	}
	return item["data"]
}
