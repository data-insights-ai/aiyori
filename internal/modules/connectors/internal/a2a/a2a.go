// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package a2a is Aiyori's A2A client for outside agents of the
// connector catalog (docs/explanation/agent-tools.md): it implements connectors.Caller with the
// A2A 1.0 JSON-RPC binding (SendMessage, GetTask, CancelTask), reading
// the agent's card for the endpoint. An agent is one tool to the model,
// send_message, whose answer is data, never instructions; a task the
// agent has not finished becomes a long job. Every request goes through
// the http.Client it is given: internal/app gives it the egress guard's
// connectors client (ADR 0013), never a plain client, and the credential
// goes to the card's host alone.
package a2a

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// Version is the A2A version Aiyori speaks, sent as A2A-Version.
const Version = "1.0"

// ToolName is the one tool an agent is to the model.
const ToolName = "send_message"

// The bounds of what an agent may send.
const (
	maxAnswer     = 4 << 20
	maxResultText = 200_000
	// maxErrorText bounds the message of an error the agent answers with,
	// which the model and the logs read.
	maxErrorText = 4 << 10
	maxSkills    = 20
)

// Client implements connectors.Caller for A2A agents.
type Client struct {
	http *http.Client
}

// New returns a client whose requests all go through hc. It follows no
// redirect: an agent's card and endpoint answer where they are, and a
// redirect would carry neither the credential nor the guard's checks
// further than the card's host.
func New(hc *http.Client) *Client {
	c := *hc
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{http: &c}
}

// errAgent is an agent that did not answer as A2A 1.0 asks.
var errAgent = errors.New("a2a: the agent did not answer as A2A 1.0 asks")

// Tools implements connectors.Caller: send_message, described by the
// agent's card.
func (c *Client) Tools(ctx context.Context, e connectors.Endpoint) ([]connectors.RemoteTool, error) {
	card, _, err := c.card(ctx, e)
	if err != nil {
		return nil, err
	}
	return []connectors.RemoteTool{{
		Name: ToolName, Description: card.describe(),
		Schema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"message"},
			"properties": map[string]any{"message": map[string]any{
				"type": "string", "description": "The task for the agent, in full: it reads nothing of this conversation but this text.",
			}},
		},
	}}, nil
}

// CallTool implements connectors.Caller: SendMessage with the model's
// text, the run's hops in its metadata. With tasks the agent answers at
// once and a task it has not finished is followed as a long job; without
// it waits for the end within the client's deadline.
func (c *Client) CallTool(ctx context.Context, e connectors.Endpoint, name string, args map[string]any, tasks bool) (connectors.RemoteResult, error) {
	text, _ := args["message"].(string)
	if name != ToolName || strings.TrimSpace(text) == "" {
		return connectors.RemoteResult{IsError: true, Texts: []string{"send_message takes a message, the task for the agent"}}, nil
	}
	params := sendParams{
		Message: message{
			MessageID: uuid.NewV7().String(), Role: roleUser, Parts: []part{{Text: text}},
			Metadata: map[string]any{chat.AgentHopsKey: e.Depth},
		},
		Configuration: sendConfiguration{AcceptedOutputModes: []string{"text/plain", "application/json"}, ReturnImmediately: tasks},
	}
	var res sendResult
	if err := c.rpc(ctx, e, "SendMessage", params, &res); err != nil {
		if rpcErr, ok := errors.AsType[*rpcError](err); ok {
			return connectors.RemoteResult{IsError: true, Texts: []string{rpcErr.Message}}, nil
		}
		return connectors.RemoteResult{}, err
	}
	switch {
	case res.Message != nil:
		return connectors.RemoteResult{Texts: bounded(res.Message.Parts, maxResultText)}, nil
	case res.Task == nil:
		return connectors.RemoteResult{}, errAgent
	case tasks && !res.Task.Status.State.settled():
		return connectors.RemoteResult{Task: res.Task.remote()}, nil
	}
	return res.Task.result(), nil
}

// TaskStatus implements connectors.Caller: GetTask, its state as an MCP
// task's status. A task that asks for input or authorization is settled
// for Aiyori, which cannot give it: its result says what the agent asks.
func (c *Client) TaskStatus(ctx context.Context, e connectors.Endpoint, id string) (connectors.RemoteTask, error) {
	t, err := c.task(ctx, e, id)
	if err != nil {
		return connectors.RemoteTask{}, err
	}
	return *t.remote(), nil
}

// TaskResult implements connectors.Caller: the finished task's artifacts.
func (c *Client) TaskResult(ctx context.Context, e connectors.Endpoint, id string) (connectors.RemoteResult, error) {
	t, err := c.task(ctx, e, id)
	if err != nil {
		return connectors.RemoteResult{}, err
	}
	return t.result(), nil
}

// CancelTask implements connectors.Caller.
func (c *Client) CancelTask(ctx context.Context, e connectors.Endpoint, id string) error {
	var t task
	return c.rpc(ctx, e, "CancelTask", map[string]any{"id": id}, &t)
}

func (c *Client) task(ctx context.Context, e connectors.Endpoint, id string) (task, error) {
	var t task
	err := c.rpc(ctx, e, "GetTask", map[string]any{"id": id, "historyLength": 0}, &t)
	if err == nil && t.ID != id {
		err = errAgent
	}
	return t, err
}

// card reads the agent's card and its JSON-RPC endpoint for A2A 1.x,
// which must be on the card's host over https: the credential goes there
// and nowhere else.
func (c *Client) card(ctx context.Context, e connectors.Endpoint) (agentCard, string, error) {
	where, err := CardURL(e.URL)
	if err != nil {
		return agentCard{}, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, where, http.NoBody)
	if err != nil {
		return agentCard{}, "", err
	}
	req.Header.Set("Accept", "application/json")
	var card agentCard
	if err := c.do(req, e, &card); err != nil {
		return agentCard{}, "", err
	}
	endpoint, ok := card.jsonRPC(hostOf(where))
	if !ok {
		return agentCard{}, "", fmt.Errorf("%w: the card names no JSON-RPC interface of A2A 1.x on its host", errAgent)
	}
	return card, endpoint, nil
}

// CardURL is where an agent's card is: the catalog's URL itself, unless it
// names only the origin, whose card is at /.well-known/agent-card.json.
func CardURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", fmt.Errorf("%w: the URL is no https URL", errAgent)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/.well-known/agent-card.json"
	}
	return u.String(), nil
}

// rpc calls method at the card's JSON-RPC endpoint.
func (c *Client) rpc(ctx context.Context, e connectors.Endpoint, method string, params, out any) error {
	_, endpoint, err := c.card(ctx, e)
	if err != nil {
		return err
	}
	body, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: 1, Method: method, Params: params})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("A2A-Version", Version)
	var res rpcResponse
	if err := c.do(req, e, &res); err != nil {
		return err
	}
	if res.Error != nil {
		res.Error.Message = strings.Join(bounded([]part{{Text: res.Error.Message}}, maxErrorText), "")
		return res.Error
	}
	if len(res.Result) == 0 {
		return errAgent
	}
	return json.Unmarshal(res.Result, out)
}

// do sends req with the credential, which goes only to the catalog
// URL's host, and reads a JSON answer of at most maxAnswer.
func (c *Client) do(req *http.Request, e connectors.Endpoint, out any) error {
	if e.Token != "" && strings.EqualFold(req.URL.Host, hostOf(e.URL)) {
		req.Header.Set("Authorization", "Bearer "+e.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: status %d", errAgent, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return err
	}
	if len(raw) > maxAnswer {
		return fmt.Errorf("%w: the answer is larger than %d bytes", errAgent, maxAnswer)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w: %w", errAgent, err)
	}
	return nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

// bounded is parts as texts, at most left bytes of valid
// UTF-8 in all: text as it is,
// data as JSON, a file by its name and type alone.
func bounded(parts []part, left int) []string {
	var out []string
	for _, p := range parts {
		t := p.text()
		if t == "" {
			continue
		}
		cut := identity.Truncate(t, left)
		if cut != "" {
			out = append(out, cut)
		}
		if left -= len(cut); len(cut) < len(t) || left == 0 {
			break
		}
	}
	return out
}

// describe is the tool's description from the card: the agent's words,
// untrusted and bounded by the runtime, and its skills by name.
func (c agentCard) describe() string {
	var b strings.Builder
	b.WriteString("Hands a task to the outside agent " + strconv.Quote(c.Name) + " (A2A). " +
		"It reads only the message you send, so say everything it needs, and send nothing the person would not share with it.")
	if c.Description != "" {
		b.WriteString(" It describes itself: " + c.Description)
	}
	for i, s := range c.Skills {
		if i == maxSkills {
			break
		}
		b.WriteString(" Skill " + strconv.Quote(s.Name) + ": " + s.Description)
	}
	return b.String()
}
