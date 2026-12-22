// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Run is an assistant's run as the Runtime serves it: what it is bound to
// decides both what is offered and whose credentials sign in.
type Run struct {
	AssistantID uuid.UUID
	// ChannelID is set for a mention, PersonID for a direct conversation.
	ChannelID uuid.UUID
	PersonID  uuid.UUID
	// Guests says a guest is in the run's conversation (docs/explanation/guests.md): the run
	// then gets only the connectors bound to that channel, signed in with
	// the channel's own connection, never the organization's.
	Guests bool
	// AgentDepth is how many A2A hops led to the run; a run at
	// chat.MaxAgentDepth hands nothing to another agent.
	AgentDepth int
	// Limited says the assistant's owner limited which connectors it may
	// use (docs/explanation/connectors.md) to the catalog entries of Only: a server bound to the
	// run's scope that is not among them is missing as Restricted, never
	// signed in to nor called. It only narrows what the scope offers.
	Limited bool
	Only    []uuid.UUID
}

// allows reports whether the run may use the catalog entry id.
func (r Run) allows(id uuid.UUID) bool { return !r.Limited || slices.Contains(r.Only, id) }

// Tool is a tool of a server a run may call (docs/explanation/agent-tools.md): Name is how the
// model calls it, the catalog's name of the server and the tool's own
// joined by "__"; Remote is the tool's name at the server. Writes is true
// unless the server marks it read-only, so a tool that says nothing asks
// the person first.
type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
	Writes      bool
	// Destructive: the server declares it destroys data.
	Destructive bool
	ServerID    uuid.UUID
	Server      string
	Remote      string
	// Title is the catalog's title of its server, as people know it.
	Title string
}

// Result is what a tool returned, as texts the run's rules redact and
// cut, and whose credentials the call used: the connection (zero for a
// server without sign-in) of which side.
type Result struct {
	Texts   []string
	IsError bool
	// UI is a form the server offers in A2UI (an embedded resource of
	// A2UIMediaType), shown in the run's answer once it passes the
	// catalog; never text for the model.
	UI           []byte
	ConnectionID uuid.UUID
	Side         string
	// Task is the long job the server made of the call, in place of its
	// result.
	Task *Task
}

// A2UIMediaType is the media type of an A2UI form in an MCP result's
// embedded resource. An MCP App (HTML for an iframe) is never rendered.
const A2UIMediaType = "application/json+a2ui"

// Task is a long job of a server, an MCP task or an A2A task not finished
// yet: its id, its status, the server's message and how often to ask
// again.
type Task struct {
	ID        string
	Status    string
	Message   string
	PollEvery time.Duration
}

// The statuses of a long job, as MCP names them.
const (
	TaskWorking       = "working"
	TaskInputRequired = "input_required"
	TaskCompleted     = "completed"
	TaskFailed        = "failed"
	TaskCanceled      = "cancelled" //nolint:misspell // the MCP wire value
)

// Offer is what the connectors offer a run: their tools, and the servers
// bound to its scope that it misses.
type Offer struct {
	Tools   []Tool
	Missing []Missing
}

// Missing is a server bound to a run's scope whose tools it misses: its
// side is not connected (NotConnected), or the server failed.
type Missing struct {
	Title        string
	ServerID     uuid.UUID
	NotConnected bool
	// Restricted: the assistant's owner limited it to other connectors.
	Restricted bool
	// Err is why, for the log alone.
	Err error
}

// Availability is whether a run would use a catalog entry, and why not.
type Availability string

// The availabilities, in the order a run decides them.
const (
	// AvailableActive: the run gets its tools.
	AvailableActive Availability = "active"
	// AvailableDisabled: an admin turned the built-in connector off, or it
	// has no app of the installation's and the asker none of their own.
	AvailableDisabled Availability = "disabled"
	// AvailableNotBound: a remote server nobody bound to the run's scopes.
	AvailableNotBound Availability = "notBound"
	// AvailableRestricted: the assistant's owner limited it (Run.Limited).
	AvailableRestricted Availability = "restricted"
	// AvailableNotConnected: its side, or for a built-in connector the
	// person who asks, holds no connection.
	AvailableNotConnected Availability = "notConnected"
)

// Available is a catalog entry as a run of an assistant would find it,
// for the view of what an assistant can do (docs/explanation/connectors.md): never a token,
// and of connections only the asker's own.
type Available struct {
	Server Server
	Availability
	// Mine are the asker's own connections it would use: their accounts
	// at a built-in connector, their sign-in for a direct conversation's
	// remote server. Never another person's or a channel's.
	Mine []Connection
	// Needs are the scopes a key needs for its tools: a built-in
	// connector's tools' own, connector:read for a remote server.
	Needs []string
}

// Available lists every catalog entry as run, asked by asker, would find
// it. It checks no caller: the assistant module's view decided that the
// asker sees the assistant and, for a channel's run, is its member.
func (s *Service) Available(ctx context.Context, r Run, asker uuid.UUID) ([]Available, error) {
	servers, err := s.store.Servers(ctx)
	if err != nil {
		return nil, err
	}
	bound, err := s.store.RunConnectors(ctx, r)
	if err != nil {
		return nil, err
	}
	out := make([]Available, 0, len(servers))
	for _, srv := range servers {
		var a Available
		if srv.Kind == KindBuiltin {
			a, err = s.builtinAvailable(ctx, srv, r, asker)
		} else {
			on := slices.ContainsFunc(bound, func(c Connector) bool { return c.ServerID == srv.ID && (!r.Guests || c.Scope == ScopeChannel) })
			a, err = s.remoteAvailable(ctx, srv, r, on)
		}
		if err != nil {
			return nil, err
		}
		for i := range a.Mine {
			a.Mine[i].Sealed = nil // the tokens never leave the module
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Service) builtinAvailable(ctx context.Context, srv Server, r Run, asker uuid.UUID) (Available, error) {
	a := Available{Server: srv, Availability: AvailableDisabled}
	b, err := s.builtinOf(srv)
	if err != nil || !srv.Enabled {
		return a, nil //nolint:nilerr // a provider not built reads as off
	}
	for _, t := range b.Tools() {
		if t.Needs != "" && !slices.Contains(a.Needs, t.Needs) {
			a.Needs = append(a.Needs, t.Needs)
		}
	}
	if !r.allows(srv.ID) {
		a.Availability = AvailableRestricted
		return a, nil
	}
	if a.Mine, err = s.personConnections(ctx, srv, asker); err != nil {
		return Available{}, err
	}
	// Without the installation's app only the accounts connected with
	// the people's own apps act, as a run's offer decides it.
	installed, err := s.hasInstallationApp(ctx, srv.ID)
	if err != nil {
		return Available{}, err
	}
	if !installed {
		a.Mine = slices.DeleteFunc(a.Mine, func(c Connection) bool { return c.App != AppOwn })
		if len(a.Mine) == 0 {
			return a, nil // disabled
		}
	}
	a.Availability = AvailableNotConnected
	if len(a.Mine) > 0 {
		a.Availability = AvailableActive
	}
	return a, nil
}

func (s *Service) remoteAvailable(ctx context.Context, srv Server, r Run, bound bool) (Available, error) {
	a := Available{Server: srv, Needs: []string{identity.ScopeConnectorRead}}
	switch {
	case !bound:
		a.Availability = AvailableNotBound
	case !r.allows(srv.ID):
		a.Availability = AvailableRestricted
	case srv.Auth == AuthNone:
		a.Availability = AvailableActive
	default:
		side, owner := sideOf(r)
		conn, err := sideConnection(ctx, s.store, srv, side, owner, !r.Guests)
		switch {
		case errors.Is(err, ErrNotConnected):
			a.Availability = AvailableNotConnected
		case err != nil:
			return Available{}, err
		default:
			a.Availability = AvailableActive
			if side == SidePerson {
				a.Mine = []Connection{conn}
			}
		}
	}
	return a, nil
}
