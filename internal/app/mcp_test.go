// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/httpx/v2/middleware/requestid"
	"github.com/bds421/rho-kit/httpx/v2/middleware/stack"

	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// rpc sends one JSON-RPC request to the MCP endpoint with the
// authorization given and returns the HTTP status and the decoded answer.
func (w keyWorld) rpc(t *testing.T, authorization, method string, params any) (int, map[string]any) {
	t.Helper()
	return w.rpcWith(t, authorization, "", method, params)
}

// rpcWith is rpc presenting an invocation's read handle when it is not
// empty (Aiyori-Invocation, ADR 0040).
func (w keyWorld) rpcWith(t *testing.T, authorization, handle, method string, params any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, endpointPath(t, "callMcp"), bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Origin", "https://chat.example")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if handle != "" {
		req.Header.Set(identity.InvocationHeader, handle)
	}
	rec := httptest.NewRecorder()
	requestid.WithRequestID(w.app.handler).ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s: %v", rec.Code, rec.Body, err)
	}
	return rec.Code, out
}

// tool calls a tool with token and returns what it answered (toolAnswer).
func (w keyWorld) tool(t *testing.T, token, name string, args map[string]any) map[string]any {
	t.Helper()
	code, out := w.rpc(t, "Bearer "+token, "tools/call", map[string]any{"name": name, "arguments": args})
	result, ok := out["result"].(map[string]any)
	if code != http.StatusOK || !ok {
		t.Fatalf("%s: %d %v", name, code, out)
	}
	return toolAnswer(result)
}

// toolAnswer is what a tool result says: its structured content, else the
// JSON of its first text item, with a file item's bytes in base64 under
// "content"; a tool error's text is under "error".
func toolAnswer(result map[string]any) map[string]any {
	if structured, ok := result["structuredContent"].(map[string]any); ok {
		return structured
	}
	content, _ := result["content"].([]any)
	out := map[string]any{}
	if len(content) == 0 {
		return out
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	_ = json.Unmarshal([]byte(text), &out) // a tool error's text may be plain
	if result["isError"] == true {
		out["error"] = text
	}
	if len(content) > 1 {
		item := content[1].(map[string]any)
		if resource, ok := item["resource"].(map[string]any); ok {
			out["content"] = cmp.Or(resource["blob"], resource["text"])
		} else {
			out["content"] = item["data"]
		}
	}
	return out
}

// listed are the names of the tools a key sees.
func (w keyWorld) listed(t *testing.T, token string) map[string]bool {
	t.Helper()
	code, out := w.rpc(t, "Bearer "+token, "tools/list", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("tools/list: %d %v", code, out)
	}
	names := map[string]bool{}
	for _, tool := range out["result"].(map[string]any)["tools"].([]any) {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	return names
}

// session is the owner's browser session.
func (w keyWorld) session(t *testing.T, user uuid.UUID) context.Context {
	return identity.WithPrincipal(t.Context(), identity.Principal{UserID: user, Role: identity.RoleMember, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
}

// fullKey is the owner's key with every scope and no channel limit, which
// also seeds the modules' data through their operations.
func (w keyWorld) fullKey(t *testing.T) string {
	t.Helper()
	scopes, err := testScopes()
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(),
		identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	issued, err := w.app.parts.Keys.CreateMyAPIKey(ctx, identity.NewAPIKey{Name: "agent", Scopes: scopes.Names()})
	if err != nil {
		t.Fatal(err)
	}
	return issued.Token
}

// person adds an enabled member.
func (w keyWorld) person(t *testing.T, name string) uuid.UUID {
	t.Helper()
	id := uuid.NewV7()
	if err := w.accounts.InsertUser(t.Context(), identity.User{ID: id, Kind: identity.KindPerson, Email: strings.ToLower(name) + "@example.org",
		DisplayName: name, Role: identity.RoleMember, Handle: id[:], CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTheMCPEndpointTakesOnlyAPIKeys(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	if code, _ := w.rpc(t, "", "tools/list", map[string]any{}); code != http.StatusUnauthorized {
		t.Errorf("without a key: %d, want 401", code)
	}
	if code, _ := w.rpc(t, "Bearer aiyori_nope_nope", "tools/list", map[string]any{}); code != http.StatusUnauthorized {
		t.Errorf("unknown key: %d, want 401", code)
	}
	h := requireKey("the MCP endpoint", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("a session reached the endpoint") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(w.session(t, w.bob), http.MethodPost, endpointPath(t, "callMcp"), nil))
	if rec.Code != http.StatusForbidden {
		t.Errorf("a browser session: %d, want 403", rec.Code)
	}
}

// A key sees the tools it may call: one limited to channels neither
// set_status (one's status is workspace-wide) nor the admin's.
func TestTheListFollowsTheKey(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	limited, full := w.listed(t, w.token), w.listed(t, w.fullKey(t))
	for name, want := range map[string][2]bool{
		"send_message": {true, true}, "read_conversation": {true, true}, "catch_up": {true, true}, "upload_file": {true, true},
		"set_status": {false, true}, "describe_api": {true, true}, "call_api": {true, true}, "postMessage": {false, false},
		"search_messages": {true, true}, "schedule_message": {true, true}, "remind_me": {true, true},
	} {
		if limited[name] != want[0] || full[name] != want[1] {
			t.Errorf("%s: limited key %v, full key %v; want %v", name, limited[name], full[name], want)
		}
	}
	if admin := w.listed(t, w.adminToken); admin["send_message"] || !admin["call_api"] {
		t.Errorf("a key with only admin sees %v", admin)
	}
}

// A task tool calls the operations themselves: the key's channel limit
// and scopes hold, and a limits.Refusal says what is missing.
func TestAToolCallHoldsTheKeysLimits(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	posted := w.tool(t, w.token, "send_message", map[string]any{"to": "#allowed", "text": "from MCP"})
	if posted["id"] == nil || posted["conversation"] != "#allowed" {
		t.Errorf("post in its channel: %v", posted)
	}
	for _, to := range []string{"#other", w.other.String()} {
		if other := w.tool(t, w.token, "send_message", map[string]any{"to": to, "text": "x"}); other["error"] == nil {
			t.Errorf("post in another channel (%s): %v, want an error", to, other)
		}
	}
	users := w.tool(t, w.token, "call_api", map[string]any{"operation": "listUsers"})
	detail, _ := users["body"].(map[string]any)["detail"].(string)
	if users["status"] != 403.0 || !strings.Contains(detail, "limited to channels") {
		t.Errorf("an operation closed to a limited key: %v, want 403 with the reason", users)
	}
	if listed := w.tool(t, w.adminToken, "call_api", map[string]any{"operation": "listUsers"}); listed["status"] != 200.0 {
		t.Errorf("the admin key: %v, want 200", listed)
	}
	status := w.tool(t, w.token, "set_status", map[string]any{"emoji": "🌴", "text": "away"})
	if !strings.Contains(status["error"].(string), "limited to channels") {
		t.Errorf("set_status with a limited key: %v", status)
	}
}

// Names resolve through the API. Writing takes only a whole name, or an
// id, and a bare word only as a channel; a part of a name is refused
// With the candidates. Reading also takes the one name a part fits.
func TestWritingResolvesExactlyReadingFindsParts(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	w.person(t, "Bobby")
	key := w.fullKey(t)
	direct := w.tool(t, key, "send_message", map[string]any{"to": "@Bob", "text": "hi Bob"})
	if direct["error"] != nil || !strings.Contains(direct["conversation"].(string), "@Bob") {
		t.Errorf("@Bob: %v", direct)
	}
	for to, want := range map[string][]string{
		"@Bo":   {"nobody is named exactly", "Bob (", "Bobby ("},
		"@Bobb": {"nobody is named exactly", "Bobby ("},
		"bob":   {"no channel #bob", "@bob"},
	} {
		got := w.tool(t, key, "send_message", map[string]any{"to": to, "text": "hi"})
		msg, _ := got["error"].(string)
		for _, part := range want {
			if !strings.Contains(msg, part) {
				t.Errorf("send_message to %s: %v, want %q in the error", to, got, part)
			}
		}
	}
	if got := w.tool(t, key, "read_conversation", map[string]any{"conversation": "@Bo"}); !strings.Contains(fmt.Sprint(got["error"]), "ambiguous") {
		t.Errorf("reading @Bo: %v", got)
	}
	if got := w.tool(t, key, "read_conversation", map[string]any{"conversation": "bob"}); got["conversation"] != "@Bob" {
		t.Errorf("reading bob finds the conversation with Bob: %v", got)
	}
	people := w.tool(t, key, "find_person", map[string]any{"query": "bo"})
	if list, _ := people["people"].([]any); len(list) != 2 {
		t.Errorf("find_person bo: %v", people)
	}
	channels := w.tool(t, key, "find_channel", map[string]any{"query": "oth"})
	if list, _ := channels["channels"].([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "#other" {
		t.Errorf("find_channel oth: %v", channels)
	}
	if missing := w.tool(t, key, "read_conversation", map[string]any{"conversation": "#nowhere"}); !strings.Contains(missing["error"].(string), "find_channel") {
		t.Errorf("#nowhere: %v", missing)
	}
	read := w.tool(t, key, "read_conversation", map[string]any{"conversation": "@Bob"})
	if msgs, _ := read["messages"].([]any); len(msgs) != 1 || msgs[0].(map[string]any)["author"] != "Ada" {
		t.Errorf("the direct conversation with Bob: %v", read)
	}
}

// A file goes in and comes out in base64, through the same operations
// as over HTTP.
func TestFilesTravelInBase64(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	content := []byte{0x89, 0x00, 0xff, 0x10}
	upload := w.tool(t, w.token, "upload_file", map[string]any{"to": "#allowed", "name": "data.bin", "content": base64.StdEncoding.EncodeToString(content)})
	id, _ := upload["file_id"].(string)
	if id == "" {
		t.Fatalf("upload: %v", upload)
	}
	if posted := w.tool(t, w.token, "send_message", map[string]any{"to": "#allowed", "text": "see the file", "file_ids": []any{id}}); posted["id"] == nil {
		t.Fatalf("attach: %v", posted)
	}
	got := w.tool(t, w.token, "get_file", map[string]any{"file_id": id})
	if got["name"] != "data.bin" || got["content"] != base64.StdEncoding.EncodeToString(content) {
		t.Errorf("download: %v", got)
	}
	if bad := w.tool(t, w.token, "upload_file", map[string]any{"to": "#allowed", "name": "x", "content": "%%"}); bad["error"] == nil {
		t.Errorf("content not in base64: %v, want an error", bad)
	}
}

// An agent catches up, reads what is new and answers in its thread.
func TestAnAgentCatchesUpAndAnswersInTheThread(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	bob := w.session(t, w.bob)
	if _, err := w.app.chatParts.Channels.Join(bob, w.allowed); err != nil {
		t.Fatal(err)
	}
	question, err := w.app.chatParts.Messages.Post(bob, w.allowed, chat.NewMessage{Markdown: "Who reviews the release notes?"})
	if err != nil {
		t.Fatal(err)
	}
	key := w.fullKey(t)
	caught := w.tool(t, key, "catch_up", nil)
	conversations, _ := caught["conversations"].([]any)
	var allowed map[string]any
	for _, c := range conversations {
		if c.(map[string]any)["conversation"] == "#allowed" {
			allowed = c.(map[string]any)
		}
	}
	// A channel has no count of unread messages; its unread one shows.
	if shown, _ := allowed["messages"].([]any); allowed == nil || allowed["unread"] != nil || len(shown) != 1 {
		t.Fatalf("catch_up: %v", caught)
	}
	read := w.tool(t, key, "read_conversation", map[string]any{"conversation": "#allowed", "unread": true})
	msgs, _ := read["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["author"] != "Bob" || msgs[0].(map[string]any)["id"] != question.ID.String() {
		t.Fatalf("read_conversation unread: %v", read)
	}
	reply := w.tool(t, key, "send_message", map[string]any{"thread": question.ID.String(), "text": "I do."})
	if reply["thread_root"] != question.ID.String() || reply["conversation"] != "#allowed" {
		t.Fatalf("the reply: %v", reply)
	}
	thread := w.tool(t, key, "read_thread", map[string]any{"message": question.ID.String()})
	replies, _ := thread["replies"].([]any)
	if len(replies) != 1 || replies[0].(map[string]any)["text"] != "I do." || thread["conversation"] != "#allowed" {
		t.Errorf("read_thread: %v", thread)
	}
}

// Over a real connection the tool call gets a transfer's deadlines, and
// its operation its own: a file of 1 MiB goes in and comes out, more than
// the buffering timeout of an ordinary request holds.
func TestAToolCallCarriesAFileOverAConnection(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	// rho-kit's stack as the api serves it: the endpoint is a streaming route.
	server := httptest.NewServer(stack.Default(w.app.handler, slog.New(slog.DiscardHandler), limits.StackOptions(testLimits(time.Second), realtime.Path)...))
	t.Cleanup(server.Close)
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+endpointPath(t, "callMcp"), bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+w.token)
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close() //nolint:errcheck // read-only
		var out struct {
			Result map[string]any `json:"result"`
		}
		if err := json.UnmarshalRead(res.Body, &out); err != nil {
			t.Fatalf("%s: %d: %v", name, res.StatusCode, err)
		}
		return toolAnswer(out.Result)
	}
	content := bytes.Repeat([]byte{0xff, 0x00}, 512<<10)
	upload := call("upload_file", map[string]any{"to": w.allowed.String(), "name": "big.bin", "content": base64.StdEncoding.EncodeToString(content)})
	id, _ := upload["file_id"].(string)
	if id == "" {
		t.Fatalf("upload: %v", upload)
	}
	if got := call("get_file", map[string]any{"file_id": id}); got["content"] != base64.StdEncoding.EncodeToString(content) {
		t.Errorf("download: %d characters", len(got["content"].(string)))
	}
}

// The schedule's tools go through its operations: a limited key schedules
// in its channel only and sets no plain reminder; a full key does.
func TestTheScheduleToolsHoldTheKeysLimits(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	at := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	scheduled := w.tool(t, w.token, "schedule_message", map[string]any{"to": "#allowed", "text": "later", "at": at})
	if scheduled["id"] == nil || scheduled["conversation"] != "#allowed" {
		t.Errorf("schedule in its channel: %v", scheduled)
	}
	if other := w.tool(t, w.token, "schedule_message", map[string]any{"to": "#other", "text": "x", "at": at}); other["error"] == nil {
		t.Errorf("schedule in another channel: %v, want an error", other)
	}
	if plain := w.tool(t, w.token, "remind_me", map[string]any{"text": "tea", "at": at}); plain["error"] == nil {
		t.Errorf("a plain reminder with a limited key: %v, want an error", plain)
	}
	if plain := w.tool(t, w.fullKey(t), "remind_me", map[string]any{"text": "tea", "at": at}); plain["id"] == nil {
		t.Errorf("a plain reminder with a full key: %v", plain)
	}
}

// The endpoint is stateless: a key's GET (a stream of the server's
// messages) and DELETE (the end of a session) are 405, as Streamable HTTP
// asks, not the contract's 404.
func TestTheMCPEndpointOffersNoStreamOrSession(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		req := httptest.NewRequestWithContext(t.Context(), method, endpointPath(t, "callMcp"), nil)
		req.Header.Set("Authorization", "Bearer "+w.token)
		req.Header.Set("Accept", "text/event-stream")
		rec := httptest.NewRecorder()
		w.app.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d, want 405: %s", method, rec.Code, rec.Body)
		}
	}
}
