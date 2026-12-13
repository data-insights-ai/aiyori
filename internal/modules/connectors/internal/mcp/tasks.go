// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// tasksExtension is the tasks extension's name in the capabilities: a
// client that declares it takes a task (io.modelcontextprotocol/tasks)
// for a tools/call the server will finish later, and follows it with
// tasks/get, tasks/result and tasks/cancel.
const tasksExtension = "io.modelcontextprotocol/tasks"

// The bounds of following a task: how often its status is asked for,
// whatever the server's pollInterval says.
const (
	minPoll = 2 * time.Second
	maxPoll = 5 * time.Minute
)

// wireTask is a task as the server sends it.
type wireTask struct {
	TaskID        string `json:"taskId"`
	Status        string `json:"status"`
	StatusMessage string `json:"statusMessage,omitempty"`
	// PollInterval is in milliseconds.
	PollInterval int64 `json:"pollInterval,omitempty"`
}

// taskParams name a task in tasks/get, tasks/result and tasks/cancel.
type taskParams struct {
	mcp.ParamsBase
	TaskID string `json:"taskId"`
}

// taskResult is tasks/get's and tasks/cancel's answer: the task.
type taskResult struct {
	mcp.ResultBase
	wireTask
}

func (t wireTask) remote() *connectors.RemoteTask {
	poll := min(max(time.Duration(t.PollInterval)*time.Millisecond, minPoll), maxPoll)
	return &connectors.RemoteTask{ID: t.TaskID, Status: t.Status, Message: t.StatusMessage, PollEvery: poll}
}

// addTaskMethods lets client send the tasks extension's requests.
func addTaskMethods(client *mcp.Client) error {
	return errors.Join(
		mcp.AddSendingCustomMethod[*taskParams, *taskResult](client, "tasks/get"),
		mcp.AddSendingCustomMethod[*taskParams, *taskResult](client, "tasks/cancel"),
		mcp.AddSendingCustomMethod[*taskParams, *mcp.CallToolResult](client, "tasks/result"),
	)
}

// TaskStatus implements connectors.Remote: tasks/get.
func (c *Client) TaskStatus(ctx context.Context, e connectors.Endpoint, id string) (connectors.RemoteTask, error) {
	s, err := c.taskSession(ctx, e)
	if err != nil {
		return connectors.RemoteTask{}, err
	}
	defer func() { _ = s.Close() }() // a stateless session holds nothing
	res, err := mcp.CallCustomMethod[*taskParams, *taskResult](ctx, s, "tasks/get", &taskParams{TaskID: id})
	if err != nil {
		return connectors.RemoteTask{}, err
	}
	return *res.remote(), nil
}

// TaskResult implements connectors.Remote: tasks/result, the tool's
// result as CallTool reads one.
func (c *Client) TaskResult(ctx context.Context, e connectors.Endpoint, id string) (connectors.RemoteResult, error) {
	s, err := c.taskSession(ctx, e)
	if err != nil {
		return connectors.RemoteResult{}, err
	}
	defer func() { _ = s.Close() }() // a stateless session holds nothing
	res, err := mcp.CallCustomMethod[*taskParams, *mcp.CallToolResult](ctx, s, "tasks/result", &taskParams{TaskID: id})
	if err != nil {
		return connectors.RemoteResult{}, err
	}
	return resultOf(res), nil
}

// CancelTask implements connectors.Remote: tasks/cancel.
func (c *Client) CancelTask(ctx context.Context, e connectors.Endpoint, id string) error {
	s, err := c.taskSession(ctx, e)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }() // a stateless session holds nothing
	_, err = mcp.CallCustomMethod[*taskParams, *taskResult](ctx, s, "tasks/cancel", &taskParams{TaskID: id})
	return err
}

func (c *Client) taskSession(ctx context.Context, e connectors.Endpoint) (*mcp.ClientSession, error) {
	return c.connect(ctx, e, true)
}

// taskOf is the task a tools/call's result carries, nil for a result.
func taskOf(res *mcp.CallToolResult) *connectors.RemoteTask {
	raw, ok := res.Meta[tasksExtension]
	if !ok {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var t wireTask
	if json.Unmarshal(encoded, &t) != nil || t.TaskID == "" {
		return nil
	}
	return t.remote()
}

// taskTransport passes a tools/call answered with a task to the SDK,
// which reads every answer to tools/call as a result and would drop the
// task: it rewrites such an answer, as JSON or as an event of a stream,
// to an empty result that carries the task in its _meta, which the SDK
// keeps (taskOf).
type taskTransport struct {
	base http.RoundTripper
}

func (t taskTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ids, err := toolCallIDs(r)
	if err != nil || len(ids) == 0 {
		return t.base.RoundTrip(r)
	}
	resp, err := t.base.RoundTrip(r)
	if err != nil || resp.Body == nil {
		return resp, err
	}
	switch {
	case strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json"):
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxResultText*8))
		_ = resp.Body.Close()
		if err != nil {
			return nil, err
		}
		body = withTask(body, ids)
		resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		resp.Header.Del("Content-Length")
	case strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream"):
		resp.Body = newEventRewriter(resp.Body, ids)
	}
	return resp, nil
}

// toolCallIDs are the ids of the tools/call requests in r's body, which
// it reads and puts back.
func toolCallIDs(r *http.Request) (map[string]bool, error) {
	if r.Method != http.MethodPost || r.Body == nil || r.GetBody == nil {
		return nil, nil
	}
	body, err := r.GetBody()
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return nil, err
	}
	var req struct {
		ID     jsontext.Value `json:"id"`
		Method string         `json:"method"`
	}
	if json.Unmarshal(raw, &req) != nil || req.Method != "tools/call" || len(req.ID) == 0 {
		return nil, nil
	}
	return map[string]bool{string(req.ID): true}, nil
}

// withTask is a JSON-RPC message with a task in place of a result moved
// into the result's _meta, when it answers one of ids.
func withTask(msg []byte, ids map[string]bool) []byte {
	var resp struct {
		JSONRPC string         `json:"jsonrpc"`
		ID      jsontext.Value `json:"id"`
		Result  struct {
			Task *wireTask `json:"task"`
		} `json:"result"`
	}
	if json.Unmarshal(msg, &resp) != nil || !ids[string(resp.ID)] || resp.Result.Task == nil || resp.Result.Task.TaskID == "" {
		return msg
	}
	out, err := json.Marshal(map[string]any{
		"jsonrpc": resp.JSONRPC, "id": resp.ID,
		"result": map[string]any{"content": []any{}, "_meta": map[string]any{tasksExtension: resp.Result.Task}},
	})
	if err != nil {
		return msg
	}
	return out
}

// eventRewriter rewrites the data lines of an event stream with withTask.
type eventRewriter struct {
	src  io.ReadCloser
	scan *bufio.Scanner
	ids  map[string]bool
	mu   sync.Mutex
	buf  bytes.Buffer
}

func newEventRewriter(src io.ReadCloser, ids map[string]bool) *eventRewriter {
	scan := bufio.NewScanner(src)
	scan.Buffer(make([]byte, 64*1024), maxResultText*8)
	return &eventRewriter{src: src, scan: scan, ids: ids}
}

func (e *eventRewriter) Read(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for e.buf.Len() == 0 {
		if !e.scan.Scan() {
			if err := e.scan.Err(); err != nil {
				return 0, err
			}
			return 0, io.EOF
		}
		line := e.scan.Bytes()
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			line = append([]byte("data: "), withTask(bytes.TrimSpace(data), e.ids)...)
		}
		e.buf.Write(line)
		e.buf.WriteByte('\n')
	}
	return e.buf.Read(p)
}

func (e *eventRewriter) Close() error { return e.src.Close() }
