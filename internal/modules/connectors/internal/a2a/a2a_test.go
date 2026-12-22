// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package a2a_test

import (
	"cmp"
	"context"
	"crypto/x509"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/a2a"
)

// agent is a fake A2A 1.0 agent: its card at the well-known path and a
// JSON-RPC endpoint that answers SendMessage with done or a task still
// working, which GetTask then finds completed.
type agent struct {
	*httptest.Server
	mu       sync.Mutex
	requests []map[string]any
	auth     []string
	versions []string
	// endpoint is the interface URL the card names; the server's own by
	// default.
	endpoint string
	working  bool
	// refusal is the message of the error a cancel gets.
	refusal string
	// answer is the finished task's text, "Booked." when empty.
	answer string
}

func newAgent(t *testing.T) (*agent, *a2a.Client) {
	t.Helper()
	a := &agent{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/agent-card.json", func(w http.ResponseWriter, _ *http.Request) {
		endpoint := a.endpoint
		if endpoint == "" {
			endpoint = a.URL + "/rpc"
		}
		write(w, map[string]any{
			"name": "Travel", "description": "Books trips.",
			"supportedInterfaces": []map[string]any{
				{"url": "https://elsewhere.example/grpc", "protocolBinding": "GRPC", "protocolVersion": "1.0"},
				{"url": endpoint, "protocolBinding": "JSONRPC", "protocolVersion": "1.0"},
			},
			"skills": []map[string]any{{"id": "book", "name": "Book", "description": "Books a flight."}},
		})
	})
	mux.HandleFunc("POST /rpc", a.rpc)
	a.Server = httptest.NewTLSServer(mux)
	t.Cleanup(a.Close)
	roots := x509.NewCertPool()
	roots.AddCert(a.Certificate())
	hc := egress.New(func(context.Context, string, int) (bool, error) { return false, nil }, egress.WithAnyAddress(), egress.WithRoots(roots)).Connectors()
	return a, a2a.New(hc)
}

func (a *agent) rpc(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	a.requests = append(a.requests, map[string]any{"method": req.Method, "params": req.Params})
	a.auth = append(a.auth, r.Header.Get("Authorization"))
	a.versions = append(a.versions, r.Header.Get("A2A-Version"))
	working := a.working
	answer := cmp.Or(a.answer, "Booked.")
	a.mu.Unlock()
	done := map[string]any{
		"id": "t1", "contextId": "c1", "status": map[string]any{"state": "TASK_STATE_COMPLETED"},
		"artifacts": []map[string]any{{"artifactId": "a", "parts": []map[string]any{{"text": answer}, {"data": map[string]any{"flight": "LX 1"}}}}},
	}
	switch {
	case req.Method == "SendMessage" && working:
		write(w, map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"task": map[string]any{
			"id": "t1", "status": map[string]any{"state": "TASK_STATE_WORKING", "message": map[string]any{
				"role": "ROLE_AGENT", "parts": []map[string]any{{"text": "Searching"}},
			}},
		}}})
	case req.Method == "SendMessage":
		write(w, map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"task": done}})
	case req.Method == "GetTask":
		write(w, map[string]any{"jsonrpc": "2.0", "id": 1, "result": done})
	default:
		write(w, map[string]any{"jsonrpc": "2.0", "id": 1, "error": map[string]any{"code": -32002, "message": cmp.Or(a.refusal, "not cancelable")}})
	}
}

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, v)
}

// The agent is one tool described by its card; a call sends the text
// with the hops and the version, the credential to the agent's host, and
// returns the task's artifacts as texts.
func TestAnAgentIsOneToolThatSendsTheTask(t *testing.T) {
	a, c := newAgent(t)
	e := connectors.Endpoint{URL: a.URL, Token: "secret", Depth: 2}
	tools, err := c.Tools(t.Context(), e)
	if err != nil || len(tools) != 1 || tools[0].Name != "send_message" || tools[0].ReadOnly || !strings.Contains(tools[0].Description, "Books a flight.") {
		t.Fatalf("tools %+v: %v", tools, err)
	}
	res, err := c.CallTool(t.Context(), e, "send_message", map[string]any{"message": "Book Zurich"}, false)
	if err != nil || res.IsError || len(res.Texts) != 2 || res.Texts[0] != "Booked." || res.Texts[1] != `{"flight":"LX 1"}` {
		t.Fatalf("result %+v: %v", res, err)
	}
	params, _ := a.requests[0]["params"].(map[string]any)
	msg, _ := params["message"].(map[string]any)
	meta, _ := msg["metadata"].(map[string]any)
	if meta["aiyori.hops"] != float64(2) || msg["role"] != "ROLE_USER" || a.auth[0] != "Bearer secret" || a.versions[0] != "1.0" {
		t.Errorf("request %v, auth %q, version %q", a.requests[0], a.auth[0], a.versions[0])
	}
}

// A task the agent has not finished is a long job with tasks; its status
// and result come from GetTask, and a cancel the agent refuses fails.
func TestAnUnfinishedTaskIsALongJob(t *testing.T) {
	a, c := newAgent(t)
	a.working = true
	e := connectors.Endpoint{URL: a.URL}
	res, err := c.CallTool(t.Context(), e, "send_message", map[string]any{"message": "Book"}, true)
	if err != nil || res.Task == nil || res.Task.ID != "t1" || res.Task.Status != connectors.TaskWorking || res.Task.Message != "Searching" {
		t.Fatalf("result %+v: %v", res, err)
	}
	st, err := c.TaskStatus(t.Context(), e, "t1")
	if err != nil || st.Status != connectors.TaskCompleted {
		t.Fatalf("status %+v: %v", st, err)
	}
	if out, err := c.TaskResult(t.Context(), e, "t1"); err != nil || out.Texts[0] != "Booked." {
		t.Errorf("result %+v: %v", out, err)
	}
	if err := c.CancelTask(t.Context(), e, "t1"); err == nil {
		t.Error("a refused cancel succeeded")
	}
	if a.auth[0] != "" {
		t.Errorf("a server without sign-in got %q", a.auth[0])
	}
}

// A card whose JSON-RPC interface is on another host is refused: the
// credential would go there.
func TestAnInterfaceOnAnotherHostIsRefused(t *testing.T) {
	a, c := newAgent(t)
	a.endpoint = "https://elsewhere.example/rpc"
	if _, err := c.Tools(t.Context(), connectors.Endpoint{URL: a.URL, Token: "secret"}); err == nil {
		t.Fatal("an interface on another host was used")
	}
	if len(a.requests) != 0 {
		t.Errorf("requests %v", a.requests)
	}
}

// The card is the catalog's URL, or at the well-known path of an origin.
func TestCardURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://agent.example":                  "https://agent.example/.well-known/agent-card.json",
		"https://agent.example/":                 "https://agent.example/.well-known/agent-card.json",
		"https://agent.example/agents/card.json": "https://agent.example/agents/card.json",
	} {
		if got, err := a2a.CardURL(in); err != nil || got != want {
			t.Errorf("%s: %s, %v", in, got, err)
		}
	}
	if _, err := a2a.CardURL("http://agent.example"); err == nil {
		t.Error("plain http was taken")
	}
}

// An agent's error message is its words, which the model and the logs
// read: it is cut to a few KiB.
func TestAnAgentsErrorIsBounded(t *testing.T) {
	a, c := newAgent(t)
	a.refusal = strings.Repeat("no ", 100_000)
	err := c.CancelTask(t.Context(), connectors.Endpoint{URL: a.URL}, "t1")
	if err == nil || len(err.Error()) > 5<<10 {
		t.Fatalf("an error of %d bytes", len(err.Error()))
	}
}

// An answer or error too long is cut between characters, never within
// one: half a character is no text, and storing the result would fail.
func TestALongAnswerIsCutBetweenCharacters(t *testing.T) {
	a, c := newAgent(t)
	long := "a" + strings.Repeat("ü", 200_000)
	a.answer, a.refusal = long, long
	e := connectors.Endpoint{URL: a.URL}
	res, err := c.TaskResult(t.Context(), e, "t1")
	if err != nil || len(res.Texts) != 1 || !utf8.ValidString(res.Texts[0]) || !strings.HasPrefix(long, res.Texts[0]) {
		t.Errorf("%d texts, the first valid %v: %v", len(res.Texts), len(res.Texts) > 0 && utf8.ValidString(res.Texts[0]), err)
	}
	if err := c.CancelTask(t.Context(), e, "t1"); err == nil || !utf8.ValidString(err.Error()) {
		t.Error("the error is cut within a character")
	}
}
