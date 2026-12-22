// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package mcp is Aiyori's MCP client for connectors (docs/explanation/agent-tools.md):
// it implements connectors.Remote on the official Go SDK, which speaks
// MCP 2026-07-28 and falls back to 2025-11-25, over Streamable HTTP,
// adds the Skills extension's skills/list (SEP-2640), discovers how to
// sign in as MCP's authorization asks (protected resource metadata,
// RFC 8414, PKCE S256) and revokes tokens (RFC 7009); rho-kit's
// oauth2.Connector exchanges and refreshes them. Every request goes
// through the http.Client it is given: internal/app gives it the egress
// guard (ADR 0013), never a plain client, and the Connector the same.
package mcp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// The bounds of what a server may send.
const (
	maxTools      = 200
	maxSkills     = 500
	maxPages      = 20
	maxResultText = 200_000
)

// skillsExtension is the Skills extension's name in the capabilities.
const skillsExtension = "io.modelcontextprotocol/skills"

// Client implements connectors.Remote.
type Client struct {
	http *http.Client
}

// New returns a client whose requests all go through hc.
func New(hc *http.Client) *Client { return &Client{http: hc} }

// session connects to e's server for one operation; the SDK negotiates
// the protocol version. Without a standalone stream or retries a call
// ends with its answer.
func (c *Client) session(ctx context.Context, e connectors.Endpoint) (*mcp.ClientSession, error) {
	return c.connect(ctx, e, false)
}

// connect is session; with tasks it declares the tasks extension, so the
// server may answer a tools/call with a task (taskTransport).
func (c *Client) connect(ctx context.Context, e connectors.Endpoint, tasks bool) (*mcp.ClientSession, error) {
	caps := &mcp.ClientCapabilities{}
	hc := bearer(c.http, e)
	if tasks {
		caps.Extensions = map[string]any{tasksExtension: map[string]any{}}
		withTasks := *hc
		withTasks.Transport = taskTransport{base: transportOf(hc)}
		hc = &withTasks
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "aiyori", Version: "1"}, &mcp.ClientOptions{Capabilities: caps})
	if err := errors.Join(mcp.AddSendingCustomMethod[*skillsListParams, *skillsListResult](client, "skills/list"), addTaskMethods(client)); err != nil {
		return nil, err
	}
	transport := &mcp.StreamableClientTransport{
		Endpoint: e.URL, HTTPClient: hc, MaxRetries: -1, DisableStandaloneSSE: true,
	}
	s, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("mcp: connect: %w", err)
	}
	return s, nil
}

// transportOf is hc's round tripper, the default one when it has none.
func transportOf(hc *http.Client) http.RoundTripper {
	if hc.Transport == nil {
		return http.DefaultTransport
	}
	return hc.Transport
}

// bearer is hc sending e's token to e's host only: a redirect elsewhere
// does not carry it.
func bearer(hc *http.Client, e connectors.Endpoint) *http.Client {
	if e.Token == "" {
		return hc
	}
	out := *hc
	base := hc.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	out.Transport = tokenTransport{base: base, token: e.Token, host: hostOf(e.URL)}
	return &out
}

type tokenTransport struct {
	base  http.RoundTripper
	token string
	host  string
}

func (t tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.EqualFold(r.URL.Host, t.host) {
		return t.base.RoundTrip(r)
	}
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(r)
}

// Tools implements connectors.Remote.
func (c *Client) Tools(ctx context.Context, e connectors.Endpoint) ([]connectors.RemoteTool, error) {
	s, err := c.session(ctx, e)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }() // a stateless session holds nothing
	var out []connectors.RemoteTool
	for t, err := range s.Tools(ctx, nil) {
		if err != nil {
			return nil, err
		}
		if len(out) == maxTools {
			break
		}
		readOnly := t.Annotations != nil && t.Annotations.ReadOnlyHint
		out = append(out, connectors.RemoteTool{
			Name: t.Name, Description: t.Description, Schema: asObject(t.InputSchema), ReadOnly: readOnly,
			Destructive: !readOnly && destructive(t.Annotations),
		})
	}
	return out, nil
}

// asObject is a schema as a JSON object, nil for anything else.
func asObject(schema any) map[string]any {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

// CallTool implements connectors.Remote: the text of each item, and a
// note of the kind of any other, at most maxResultText in all; with
// tasks, the task the server made of the call instead.
func (c *Client) CallTool(ctx context.Context, e connectors.Endpoint, name string, args map[string]any, tasks bool) (connectors.RemoteResult, error) {
	s, err := c.connect(ctx, e, tasks)
	if err != nil {
		return connectors.RemoteResult{}, err
	}
	defer func() { _ = s.Close() }() // a stateless session holds nothing
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return connectors.RemoteResult{}, err
	}
	if task := taskOf(res); tasks && task != nil {
		return connectors.RemoteResult{Task: task}, nil
	}
	return resultOf(res), nil
}

// resultOf is a tool's result as texts, at most maxResultText in all.
func resultOf(res *mcp.CallToolResult) connectors.RemoteResult {
	out := connectors.RemoteResult{IsError: res.IsError}
	left := maxResultText
	for _, item := range res.Content {
		if ui, ok := a2uiOf(item); ok {
			out.UI = ui
			continue
		}
		text := textOf(item)
		if r := []rune(text); len(r) > left {
			text = string(r[:max(left, 0)]) + " [cut]"
		}
		left -= len([]rune(text))
		out.Texts = append(out.Texts, text)
	}
	return out
}

func textOf(item mcp.Content) string {
	switch v := item.(type) {
	case *mcp.TextContent:
		return v.Text
	case *mcp.EmbeddedResource:
		if v.Resource != nil && v.Resource.Text != "" {
			return v.Resource.Text
		}
		return "[a resource]"
	case *mcp.ResourceLink:
		return "[a link to " + v.URI + "]"
	case *mcp.ImageContent:
		return "[an image]"
	case *mcp.AudioContent:
		return "[audio]"
	default:
		return "[content]"
	}
}

// Read implements connectors.Remote: the content of each of uris, as
// text or bytes.
func (c *Client) Read(ctx context.Context, e connectors.Endpoint, uris []string) ([][]byte, error) {
	s, err := c.session(ctx, e)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }() // a stateless session holds nothing
	out := make([][]byte, len(uris))
	for i, uri := range uris {
		if out[i], err = read(ctx, s, uri); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func read(ctx context.Context, s *mcp.ClientSession, uri string) ([]byte, error) {
	res, err := s.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		return nil, err
	}
	for _, content := range res.Contents {
		if content == nil || content.URI != uri {
			continue
		}
		if content.Blob != nil {
			return content.Blob, nil
		}
		return []byte(content.Text), nil
	}
	return nil, errors.New("mcp: the server read another resource")
}

var _ connectors.Remote = (*Client)(nil)

// hostOf is a URL's host, empty for one that does not parse.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

// maxUI bounds the A2UI form a result may carry.
const maxUI = 64 << 10

// a2uiOf is the A2UI form an embedded resource carries: data that names
// components, which chat checks against its catalog before it is shown.
// An MCP App (HTML for an iframe) is no such form and stays a resource.
func a2uiOf(item mcp.Content) ([]byte, bool) {
	v, ok := item.(*mcp.EmbeddedResource)
	if !ok || v.Resource == nil || v.Resource.MIMEType != connectors.A2UIMediaType || len(v.Resource.Text) > maxUI {
		return nil, false
	}
	return []byte(v.Resource.Text), true
}

// destructive is a tool's destructiveHint as the MCP specification reads
// it: a tool that does not say may destroy (the default is true).
func destructive(a *mcp.ToolAnnotations) bool {
	return a == nil || a.DestructiveHint == nil || *a.DestructiveHint
}
