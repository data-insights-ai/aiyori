// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// refreshAhead refreshes a token that ends within it, so a call does not
// start with one that ends on the way.
const refreshAhead = time.Minute

// toolName is what providers take as a tool's name.
var toolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Runtime serves runs in the work role: it opens a connection's tokens
// for a call, refreshes them when they end, and never hands them to the
// model.
type Runtime struct {
	keeper
	remote Remote
	// agents speaks A2A to the outside agents of the catalog; nil offers
	// none.
	agents Caller
}

// NewRuntime returns the runtime on its ports: remote for MCP servers,
// agents for A2A agents (nil offers none), tokenClient to send token
// requests (oauth2.WithConnectorHTTPClient of the egress guard's
// connectors client, ADR 0013); now is time.Now when nil.
func NewRuntime(store Store, sealer Sealer, remote Remote, agents Caller, tokenClient oauth2.ConnectorOption, now func() time.Time) *Runtime {
	if now == nil {
		now = time.Now
	}
	return &Runtime{
		store: store, sealer: remoteTokens(sealer), tokens: newConnector(oauth2.NewMemoryStateStore(), tokenClient, now), now: now,
		remote: remote, agents: agents,
	}
}

// caller is what speaks to srv: the A2A client for an agent, else the
// MCP client; nil when an agent cannot be reached.
func (r *Runtime) caller(srv Server) Caller {
	if srv.Kind == KindA2A {
		return r.agents
	}
	return r.remote
}

// offers says a run may use srv: never a built-in connector, whose tools
// the api serves (BuiltinTools); an outside agent only while the run is
// less than chat.MaxAgentDepth hops down a chain of agents, so
// agents that call each other back stop there.
func (r *Runtime) offers(srv Server, s Run) bool {
	if srv.Kind == KindBuiltin {
		return false
	}
	if srv.Kind != KindA2A {
		return true
	}
	return r.agents != nil && s.AgentDepth < chat.MaxAgentDepth
}

// Tools are the tools of every server bound
// to the run's scopes its side may sign in to, each once. A server its
// side is not connected to, or that fails, is missing, so the run can
// say so, as is one the assistant's owner limited it from (Run.Limited);
// one a guest or the depth of a chain of agents keeps from the run is not
// offered at all.
func (r *Runtime) Tools(ctx context.Context, s Run) (Offer, error) {
	bound, err := r.store.RunConnectors(ctx, s)
	if err != nil {
		return Offer{}, err
	}
	var out Offer
	seen := map[uuid.UUID]bool{}
	for _, c := range bound {
		if seen[c.ServerID] || s.Guests && c.Scope != ScopeChannel {
			continue
		}
		seen[c.ServerID] = true
		srv, err := r.store.Server(ctx, c.ServerID)
		if err != nil {
			out.Missing = append(out.Missing, Missing{ServerID: c.ServerID, Err: err})
			continue
		}
		if !r.offers(srv, s) {
			continue
		}
		if !s.allows(srv.ID) {
			out.Missing = append(out.Missing, Missing{Title: srv.Title, ServerID: srv.ID, Restricted: true})
			continue
		}
		e, _, err := r.endpoint(ctx, srv, s)
		if err == nil {
			var tools []RemoteTool
			if tools, err = r.caller(srv).Tools(ctx, e); err == nil {
				out.Tools = append(out.Tools, offeredTools(srv, tools)...)
				continue
			}
		}
		out.Missing = append(out.Missing, Missing{Title: srv.Title, ServerID: srv.ID, NotConnected: errors.Is(err, ErrNotConnected), Err: err})
	}
	return out, nil
}

// offeredTools are a server's tools as the model calls them. One whose
// name a provider would not take is left out.
func offeredTools(srv Server, tools []RemoteTool) []Tool {
	var out []Tool
	for _, t := range tools {
		name := srv.Name + "__" + t.Name
		if !toolName.MatchString(name) {
			continue
		}
		schema := t.Schema
		if schema == nil {
			schema = map[string]any{"type": "object"}
		}
		out = append(out, Tool{
			Name: name, Description: describe(srv, t), Schema: schema, Writes: !t.ReadOnly, Destructive: t.Destructive,
			ServerID: srv.ID, Server: srv.Name, Remote: t.Name, Title: srv.Title,
		})
	}
	slices.SortFunc(out, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// maxToolDescription bounds what a server's description of a tool costs.
const maxToolDescription = 1000

// describe names the connector before the server's own words, which are
// the server's and so untrusted, and bounds them.
func describe(srv Server, t RemoteTool) string {
	d := []rune(t.Description)
	if len(d) > maxToolDescription {
		d = d[:maxToolDescription]
	}
	return "Connector " + srv.Title + ": " + string(d)
}

// Call calls a tool of Tools: it signs in with the side's
// connection as Tools did, again, so a connection removed since is not
// used.
func (r *Runtime) Call(ctx context.Context, s Run, t Tool, input map[string]any, tasks bool) (Result, error) {
	srv, err := r.store.Server(ctx, t.ServerID)
	if err != nil {
		return Result{}, err
	}
	if !r.offers(srv, s) {
		return Result{}, errTooDeep
	}
	if !s.allows(srv.ID) {
		return Result{}, errLimited
	}
	e, conn, err := r.endpoint(ctx, srv, s)
	if err != nil {
		return Result{}, err
	}
	res, err := r.caller(srv).CallTool(ctx, e, t.Remote, input, tasks)
	return connectorResult(res, conn), err
}

// errTooDeep is an outside agent called from a run too far down a chain
// of agents.
var errTooDeep = errors.New("connectors: the run is too deep in a chain of agents")

// errLimited is a server the run's assistant may not use (Run.Limited).
var errLimited = errors.New("connectors: the assistant's owner limited it to other connectors")

// endpoint is the server with the access token of the run's side
// (sideConnection), going out one hop below the run.
func (r *Runtime) endpoint(ctx context.Context, srv Server, s Run) (Endpoint, Connection, error) {
	if srv.Auth == AuthNone {
		return Endpoint{URL: srv.URL, Depth: s.AgentDepth + 1}, Connection{}, nil
	}
	side, owner := sideOf(s)
	e, conn, err := r.signIn(ctx, srv, side, owner, !s.Guests)
	e.Depth = s.AgentDepth + 1
	return e, conn, err
}

// signIn is the server with the access token of side's connection,
// refreshed if it ends soon.
func (r *Runtime) signIn(ctx context.Context, srv Server, side Side, owner uuid.UUID, shared bool) (Endpoint, Connection, error) {
	conn, err := sideConnection(ctx, r.store, srv, side, owner, shared)
	if err != nil {
		return Endpoint{}, Connection{}, err
	}
	// The token goes only to the server it was granted for: its resource
	// (RFC 9728, the server's URL) is in the seal's binding, the server
	// row is the api's to write.
	if conn.Resource != srv.URL {
		return Endpoint{}, Connection{}, fmt.Errorf("%w: the connection was made to another address, connect again", ErrNotConnected)
	}
	tokens, err := r.fresh(ctx, &conn, remoteProvider(conn))
	if err != nil {
		return Endpoint{}, Connection{}, err
	}
	return Endpoint{URL: srv.URL, Token: tokens.Access}, conn, nil
}

// SignIn is the server with the access token of side's connection,
// refreshed if it ends soon; a channel without one falls back to the
// organization's where the server lets it. An import signs in with it.
func (r *Runtime) SignIn(ctx context.Context, srv Server, side Side, owner uuid.UUID) (Endpoint, error) {
	e, _, err := r.signIn(ctx, srv, side, owner, true)
	return e, err
}

// sideOf is the side a run's scope signs in for: the person of a personal
// run, else the channel.
func sideOf(s Run) (side Side, owner uuid.UUID) {
	if s.PersonID != (uuid.UUID{}) {
		return SidePerson, s.PersonID
	}
	return SideChannel, s.ChannelID
}

// sideConnection is side's connection to a server. A channel without one
// signs in with the organization's only where an admin let the server's
// channels use it (Server.ChannelsUseOrganization): whoever owns a
// channel binds servers to it, and must not reach the organization's
// account that way. A person's never falls back, nor a channel's when
// shared is false: a guest is in it (docs/explanation/guests.md).
func sideConnection(ctx context.Context, store Store, srv Server, side Side, owner uuid.UUID, shared bool) (Connection, error) {
	switch {
	case side == SideOrganization:
		return orNotConnected(store.ConnectionOf(ctx, srv.ID, SideOrganization, uuid.UUID{}, ""))
	case owner == (uuid.UUID{}):
		return Connection{}, ErrNotConnected
	}
	conn, err := store.ConnectionOf(ctx, srv.ID, side, owner, "")
	if errors.Is(err, ErrNotFound) && side == SideChannel && srv.ChannelsUseOrganization && shared {
		return orNotConnected(store.ConnectionOf(ctx, srv.ID, SideOrganization, uuid.UUID{}, ""))
	}
	return orNotConnected(conn, err)
}

func orNotConnected(c Connection, err error) (Connection, error) {
	if errors.Is(err, ErrNotFound) {
		return Connection{}, ErrNotConnected
	}
	return c, err
}

// TaskStatus is a long job's status, signed
// in as Call signs in, again, so a connection removed since is not used.
func (r *Runtime) TaskStatus(ctx context.Context, s Run, serverID uuid.UUID, id string) (Task, error) {
	c, e, _, err := r.serverEndpoint(ctx, s, serverID)
	if err != nil {
		return Task{}, err
	}
	t, err := c.TaskStatus(ctx, e, id)
	return taskOf(t), err
}

// TaskResult is a finished long job's result, signed in as Call signs in.
func (r *Runtime) TaskResult(ctx context.Context, s Run, serverID uuid.UUID, id string) (Result, error) {
	c, e, conn, err := r.serverEndpoint(ctx, s, serverID)
	if err != nil {
		return Result{}, err
	}
	res, err := c.TaskResult(ctx, e, id)
	return connectorResult(res, conn), err
}

// CancelTask cancels a long job, signed in as Call signs in.
func (r *Runtime) CancelTask(ctx context.Context, s Run, serverID uuid.UUID, id string) error {
	c, e, _, err := r.serverEndpoint(ctx, s, serverID)
	if err != nil {
		return err
	}
	return c.CancelTask(ctx, e, id)
}

// errNoCaller is an outside agent while the runtime speaks no A2A.
var errNoCaller = errors.New("connectors: no client for the server's protocol")

func (r *Runtime) serverEndpoint(ctx context.Context, s Run, serverID uuid.UUID) (Caller, Endpoint, Connection, error) {
	srv, err := r.store.Server(ctx, serverID)
	if err != nil {
		return nil, Endpoint{}, Connection{}, err
	}
	c := r.caller(srv)
	if c == nil {
		return nil, Endpoint{}, Connection{}, errNoCaller
	}
	e, conn, err := r.endpoint(ctx, srv, s)
	return c, e, conn, err
}

// connectorResult is a remote result as a run reads it, with whose
// credentials it was got.
func connectorResult(res RemoteResult, conn Connection) Result {
	out := Result{Texts: res.Texts, IsError: res.IsError, UI: res.UI, ConnectionID: conn.ID, Side: string(conn.Side)}
	if res.Task != nil {
		out.Task = new(taskOf(*res.Task))
	}
	return out
}

func taskOf(t RemoteTask) Task {
	return Task(t)
}
