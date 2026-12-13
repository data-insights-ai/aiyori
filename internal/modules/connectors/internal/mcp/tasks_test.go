// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcp_test

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

type taskParams struct {
	mcp.ParamsBase
	TaskID string `json:"taskId"`
}

type taskState struct {
	mcp.ResultBase
	TaskID        string `json:"taskId"`
	Status        string `json:"status"`
	StatusMessage string `json:"statusMessage,omitempty"`
	PollInterval  int64  `json:"pollInterval,omitempty"`
}

// tasking answers a tools/call of "export" with a task, as a server of
// the tasks extension does for a long call; the rest goes to next.
func tasking(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		var call struct {
			ID     jsontext.Value `json:"id"`
			Method string         `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		if json.Unmarshal(body, &call) == nil && call.Method == "tools/call" && call.Params.Name == "export" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.MarshalWrite(w, map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": map[string]any{
				"task": map[string]any{"taskId": "t1", "status": "working", "statusMessage": "starting", "pollInterval": 30000},
			}}) // a test server's answer
			return
		}
		next.ServeHTTP(w, req)
	})
}

func TestALongCallBecomesATaskThatIsFollowed(t *testing.T) {
	r, c := newRemote(t, false)
	s := mcp.NewServer(&mcp.Implementation{Name: "drive", Version: "1"}, &mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}})
	s.AddTool(&mcp.Tool{Name: "search", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "quick"}}}, nil
	})
	var canceled atomic.Bool
	must(t, mcp.AddReceivingCustomMethod(s, "tasks/get", func(context.Context, *mcp.ServerSession, *taskParams) (*taskState, error) {
		return &taskState{TaskID: "t1", Status: "working", StatusMessage: "half", PollInterval: 10}, nil
	}))
	must(t, mcp.AddReceivingCustomMethod(s, "tasks/cancel", func(context.Context, *mcp.ServerSession, *taskParams) (*taskState, error) {
		canceled.Store(true)
		return &taskState{TaskID: "t1", Status: "cancelled"}, nil //nolint:misspell // the MCP wire value
	}))
	must(t, mcp.AddReceivingCustomMethod(s, "tasks/result", func(context.Context, *mcp.ServerSession, *taskParams) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "export.csv"}}}, nil
	}))
	mux := http.NewServeMux()
	mux.Handle("/tasks", r.guarded(tasking(stateless(func() *mcp.Server { return s }))))
	r.Config.Handler = mux
	e := connectors.Endpoint{URL: r.URL + "/tasks", Token: "tok"}

	res, err := c.CallTool(t.Context(), e, "export", nil, true)
	if err != nil || res.Task == nil || res.Task.ID != "t1" || res.Task.Message != "starting" || res.Task.PollEvery != 30*time.Second {
		t.Fatalf("call %+v: %v", res, err)
	}
	if res, err := c.CallTool(t.Context(), e, "search", nil, true); err != nil || res.Task != nil || len(res.Texts) != 1 {
		t.Fatalf("a quick call %+v: %v", res, err)
	}
	st, err := c.TaskStatus(t.Context(), e, "t1")
	if err != nil || st.Status != "working" || st.Message != "half" || st.PollEvery != 2*time.Second {
		t.Fatalf("status %+v: %v", st, err)
	}
	out, err := c.TaskResult(t.Context(), e, "t1")
	if err != nil || len(out.Texts) != 1 || out.Texts[0] != "export.csv" {
		t.Fatalf("result %+v: %v", out, err)
	}
	if err := c.CancelTask(t.Context(), e, "t1"); err != nil || !canceled.Load() {
		t.Fatalf("cancel: %v", err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
