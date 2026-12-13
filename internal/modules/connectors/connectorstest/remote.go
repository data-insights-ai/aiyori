// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// Remote is an in-memory connectors.Remote: one server's tools and
// skills, an authorization server whose token endpoint (TokenClient)
// answers any code with Tokens, and a record of the calls with the token
// each carried.
type Remote struct {
	mu sync.Mutex
	// Auth is what Authorization answers; Err fails every call.
	Auth     connectors.Authorization
	Err      error
	ToolList []connectors.RemoteTool
	// Tokens is what the token endpoint answers a code with.
	Tokens connectors.Tokens
	// Scope is the scope it answers a code with; none when empty.
	Scope string
	// SkillList is what skills/list answers; nil for a server without the
	// extension. Files hold each URI's bytes.
	SkillList []connectors.RemoteSkill
	Files     map[string][]byte
	// Result is what each tool call answers.
	Result connectors.RemoteResult
	// Task is the task a call that takes one answers with, and the task
	// tasks/get reads; TaskCalls records what was asked of it.
	Task      *connectors.RemoteTask
	TaskCalls []string
	Calls     []RemoteCall
	// Exchanged are the forms of the code exchanges.
	Exchanged []url.Values
	// BeforeExchange runs as a code exchange starts, before it is answered.
	BeforeExchange func()
	// RefuseExchange, when set, is the error value (RFC 6749 section 5.2) a
	// code is answered with, at 400 and with an error_description that must
	// not reach a log.
	RefuseExchange string
	// Refreshed counts the refreshes; each rotates the refresh token, and
	// one used twice revokes the whole family (Reused), as an
	// authorization server that detects reuse does.
	Refreshed int
	// Refreshes are the forms of the refreshes.
	Refreshes []url.Values
	Reused    bool
	// BeforeRefresh runs as a refresh starts, before it is answered.
	BeforeRefresh func()
	// RefuseRefresh, when set, is the status a refresh is answered with
	// (invalid_grant), as a server that revoked the grant or limits the
	// client answers.
	RefuseRefresh int
	used          map[string]bool
	// Listings are the tokens each skills/list carried, in order.
	Listings []string
	// Revoked are the tokens revoked, in order.
	Revoked []string
	// RevokeHook, when set, answers each revocation after it is recorded.
	RevokeHook func(ctx context.Context) error
}

// RemoteCall is a tool called with the token it carried.
type RemoteCall struct {
	Tool  string
	Token string
	Args  map[string]any
	// Tasks says the call would take a task.
	Tasks bool
	// Depth is the hops the call declares.
	Depth int
}

// Authorization implements connectors.Remote.
func (r *Remote) Authorization(context.Context, string) (connectors.Authorization, error) {
	return r.Auth, r.Err
}

// Revoke implements connectors.Remote.
func (r *Remote) Revoke(ctx context.Context, _ connectors.Connection, token string) error {
	r.mu.Lock()
	r.Revoked = append(r.Revoked, token)
	hook, err := r.RevokeHook, r.Err
	r.mu.Unlock()
	if hook != nil {
		return hook(ctx)
	}
	return err
}

// Tools implements connectors.Remote.
func (r *Remote) Tools(context.Context, connectors.Endpoint) ([]connectors.RemoteTool, error) {
	return slices.Clone(r.ToolList), r.Err
}

// CallTool implements connectors.Remote.
func (r *Remote) CallTool(_ context.Context, e connectors.Endpoint, name string, args map[string]any, tasks bool) (connectors.RemoteResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Calls = append(r.Calls, RemoteCall{Tool: name, Token: e.Token, Args: args, Tasks: tasks, Depth: e.Depth})
	if tasks && r.Task != nil {
		return connectors.RemoteResult{Task: new(*r.Task)}, r.Err
	}
	return r.Result, r.Err
}

// Skills implements connectors.Remote.
func (r *Remote) Skills(_ context.Context, e connectors.Endpoint) ([]connectors.RemoteSkill, error) {
	r.mu.Lock()
	r.Listings = append(r.Listings, e.Token)
	r.mu.Unlock()
	if r.SkillList == nil {
		return nil, connectors.ErrNoSkills
	}
	return slices.Clone(r.SkillList), r.Err
}

// Read implements connectors.Remote.
func (r *Remote) Read(_ context.Context, _ connectors.Endpoint, uris []string) ([][]byte, error) {
	out := make([][]byte, len(uris))
	for i, uri := range uris {
		content, ok := r.Files[uri]
		if !ok {
			return nil, errors.New("no such resource")
		}
		out[i] = content
	}
	return out, r.Err
}

// Called are the tool calls so far.
func (r *Remote) Called() []RemoteCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.Calls)
}

var _ connectors.Remote = (*Remote)(nil)
