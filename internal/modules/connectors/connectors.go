// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package connectors is the connectors module's root (docs/explanation/agent-tools.md, docs/explanation/connectors.md,
// docs/adr/0018-feature-modules.md): remote MCP servers and A2A agents
// admins list in a catalog, bound to the organization, a channel, a
// person or an assistant, and the connections that sign in to them with
// OAuth (PKCE, resource indicators, the issuer check, a client ID
// metadata document) or with a credential entered once. A channel run
// uses the channel's connection, or the organization's where an admin let
// the server's channels use it; a personal run only the person's own.
// Tokens are sealed at rest and never reach the model. A server that
// offers the Skills extension imports its skills into the connector's
// scope as skills like uploaded ones, waiting for approval; an
// assistant's import signs in with its owner's side. The assistant
// module, which needs this one, calls its Runtime for runs and answers
// its Scopes and Skills, which it provides through the core
// (module.Core.Skills, Late).
package connectors

import (
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// Auth is how Aiyori signs in to a server.
type Auth string

// The ways to sign in.
const (
	// AuthOAuth: OAuth 2.1 as MCP's authorization specifies; a run needs a
	// connection of its side.
	AuthOAuth Auth = "oauth"
	// AuthToken: a credential (an API key or bearer token) whoever
	// manages a side enters once, sealed like a sign-in's tokens and sent
	// as a bearer token; a run needs a connection of its side.
	AuthToken Auth = "token"
	// AuthNone: the server takes calls without credentials.
	AuthNone Auth = "none"
)

// Kind is how Aiyori speaks to a server of the catalog.
type Kind string

// The kinds of connectors (docs/explanation/connectors.md).
const (
	// KindMCP: a remote MCP server whose tools runs call.
	KindMCP Kind = "mcp"
	// KindA2A: an outside agent spoken to with A2A 1.0 (JSON-RPC),
	// which runs hand a task to as one tool (internal/a2a).
	KindA2A Kind = "a2a"
	// KindBuiltin: a provider compiled into Aiyori, without a URL; it
	// comes with Aiyori, so no admin adds one, and until a module offers
	// its provider no run is offered its tools.
	KindBuiltin Kind = "builtin"
)

// Server is an entry of the catalog: a remote MCP server or an outside
// A2A agent admins allow, or a built-in connector.
type Server struct {
	ID uuid.UUID
	// Name is how runs call it: lowercase letters, digits and hyphens, so
	// its tools are offered as <name>__<tool>.
	Name        string
	Title       string
	Description string
	URL         string
	Kind        Kind
	Auth        Auth
	// ClientID is a client registered at the server's authorization
	// server; empty uses Aiyori's client ID metadata document.
	ClientID string
	Scopes   []string
	// ChannelsUseOrganization lets a channel without a connection of its
	// own sign in with the organization's. An admin decides it, since a
	// channel's owner binds servers to it and would otherwise reach the
	// organization's account.
	ChannelsUseOrganization bool
	// Accesses are what the catalog offers of a built-in connector, each a
	// person may grant at consent; none for a remote one, whose sign-in
	// asks for Scopes.
	Accesses []string
	// Enabled is off when an admin turned a built-in connector off for the
	// organization: no run is offered its tools and nobody connects it.
	Enabled bool
	// OwnApps lets people connect a built-in connector's accounts with
	// OAuth apps of their own (OwnApp); an admin decides it, on by
	// default. Off, the connections made with one stay unused.
	OwnApps   bool
	CreatedBy uuid.UUID
	CreatedAt time.Time
}

// Scope is what a connector is bound to; skills have the same scopes
// (module.SkillScope).
type Scope = module.SkillScope

// The scopes of connectors.
const (
	ScopeOrganization Scope = "organization"
	ScopeChannel      Scope = "channel"
	ScopePerson       Scope = "person"
	ScopeAssistant    Scope = "assistant"
)

// Connector binds a server to the organization, a channel, a person or
// an assistant: runs in that scope may use it. Binding brings no
// credentials.
type Connector struct {
	ID       uuid.UUID
	ServerID uuid.UUID
	Scope    Scope
	// OwnerID is the channel, person or assistant; zero for the
	// organization.
	OwnerID   uuid.UUID
	CreatedBy uuid.UUID
	CreatedAt time.Time
	Import    Import
}

// ImportState is where the import of a connector's skills is.
type ImportState string

// The states of an import; empty for none yet.
const (
	ImportQueued ImportState = "queued"
	ImportDone   ImportState = "done"
	ImportFailed ImportState = "failed"
)

// Import is the last import of a connector's skills: how many it brought
// and, when it failed or left skills out, why.
type Import struct {
	State   ImportState
	Count   int
	Problem Problem
	At      *time.Time
}

// Side is whose connection a run signs in with.
type Side string

// The sides of a connection: the organization's and a channel's serve
// the channel side's runs, a person's only their own.
const (
	SideOrganization Side = "organization"
	SideChannel      Side = "channel"
	SidePerson       Side = "person"
)

// Connection is a sign-in to a server of the catalog: the sealed tokens
// and what refreshing them needs.
type Connection struct {
	ID       uuid.UUID
	ServerID uuid.UUID
	Side     Side
	// OwnerID is the channel or person; zero for the organization.
	OwnerID uuid.UUID
	// Account is the address the provider confirms (Google's ID token),
	// which tells a side's connections to one server apart; empty for a
	// remote server, which confirms none, so a side holds one connection
	// to it.
	Account string
	// Subject is the provider's stable id of a built-in connector's
	// account (Google's `sub`), which the address may change under; empty
	// for a remote server. The grant at the provider is per subject and
	// app, so it is revoked only with the last connection holding both.
	// Not in the seal's binding: it tells no connections apart that the
	// address does not.
	Subject string
	// App is the OAuth app it signed in with, the organization's unless
	// the person brought their own.
	App App
	// Accesses are what the person granted at consent, of a built-in
	// connector's; a remote server's grant is Scopes.
	Accesses []string
	// Granted are the accesses a built-in connector's grant holds, which
	// Accesses may take without a new sign-in; read from Scopes, not
	// stored.
	Granted       []string
	Issuer        string
	TokenEndpoint string
	// RevocationEndpoint revokes the tokens when the connection goes;
	// empty when the authorization server names none.
	RevocationEndpoint string
	ClientID           string
	Resource           string
	Scopes             string
	// Sealed holds the Tokens, sealed to the connection.
	Sealed      []byte
	ExpiresAt   *time.Time
	Version     int
	ConnectedBy uuid.UUID
	ConnectedAt time.Time
	RefreshedAt *time.Time
}

// App is whose OAuth app a connection signed in with.
type App string

// The apps.
const (
	// AppOrganization: the installation's, the catalog entry's client.
	AppOrganization App = "organization"
	// AppOwn: an app the person registered for their own account.
	AppOwn App = "own"
)

// Tokens are what a sign-in gives: never logged, exported or shown, and
// only opened for a call.
type Tokens struct {
	Access  string    `json:"a"`
	Refresh string    `json:"r,omitempty"`
	Expiry  time.Time `json:"e,omitzero"`
}

// Problem says why something about a connector failed; the web app
// translates it.
type Problem string

// The problems of connectors.
const (
	ProblemUnavailable  Problem = "unavailable"
	ProblemNoClient     Problem = "noClient"
	ProblemSignIn       Problem = "signIn"
	ProblemNotConnected Problem = "notConnected"
	ProblemNoSkills     Problem = "noSkills"
	ProblemVerification Problem = "verification"
	ProblemDynamic      Problem = "dynamic"
	ProblemTooLarge     Problem = "tooLarge"
	ProblemInvalid      Problem = "invalid"
	ProblemNameTaken    Problem = "nameTaken"
	// ProblemDisabled: an admin turned the built-in connector off.
	ProblemDisabled Problem = "disabled"
	// ProblemOwnAppsOff: an admin lets nobody use an app of their own.
	ProblemOwnAppsOff Problem = "ownAppsOff"
)

// Failed is a connector's step that failed for a reason the caller can
// act on; it is an ErrInvalidInput.
type Failed struct{ Problem Problem }

func (e *Failed) Error() string { return fmt.Sprintf("connector: %s", e.Problem) }

// Unwrap makes it an ErrInvalidInput.
func (e *Failed) Unwrap() error { return ErrInvalidInput }

func failed(p Problem) error { return &Failed{Problem: p} }
