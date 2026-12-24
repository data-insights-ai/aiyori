// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Store keeps the catalog, the connectors and the connections;
// internal/postgres implements it. A lookup that finds nothing returns
// ErrNotFound. Each write stores its event in its transaction, and each
// connector it removes writes Removed there too.
type Store interface {
	// InsertServer: ErrConflict when the name is taken.
	InsertServer(ctx context.Context, s Server, ev Event) error
	// DeleteServer removes a server with its connectors and its
	// connections.
	DeleteServer(ctx context.Context, id uuid.UUID, ev Event) error
	Server(ctx context.Context, id uuid.UUID) (Server, error)
	Servers(ctx context.Context) ([]Server, error)
	// PutBuiltinServer writes a built-in connector's catalog entry as its
	// module says: a new one as InsertServer, an existing one (by id) with
	// its name, title, description and accesses, keeping the rest; no
	// screen is told. ErrConflict when another server has the name.
	PutBuiltinServer(ctx context.Context, s Server) error
	// SetChannelsUseOrganization sets Server.ChannelsUseOrganization.
	SetChannelsUseOrganization(ctx context.Context, id uuid.UUID, allowed bool, ev Event) error
	// SetServerEnabled sets Server.Enabled.
	SetServerEnabled(ctx context.Context, id uuid.UUID, enabled bool, ev Event) error
	// SetServerOwnApps sets Server.OwnApps.
	SetServerOwnApps(ctx context.Context, id uuid.UUID, on bool, ev Event) error
	// InsertApp: ErrConflict when the owner has an app of the client at
	// the server already.
	InsertApp(ctx context.Context, a OwnApp, ev Event) error
	App(ctx context.Context, id uuid.UUID) (OwnApp, error)
	// AppOf is the owner's app of a client at a server.
	AppOf(ctx context.Context, owner, serverID uuid.UUID, clientID string) (OwnApp, error)
	Apps(ctx context.Context, owner uuid.UUID) ([]OwnApp, error)
	SetAppSecret(ctx context.Context, id uuid.UUID, sealed []byte, at time.Time, ev Event) error
	// DeleteApp removes an app no connection of its owner signed in
	// with; ErrConflict while one does.
	DeleteApp(ctx context.Context, id uuid.UUID, ev Event) error
	// InstallationApp is a built-in connector's installation app.
	InstallationApp(ctx context.Context, serverID uuid.UUID) (InstallationApp, error)
	// PutInstallationApp stores a in place of its server's, deletes the
	// connections signed in with another client of it and answers them.
	PutInstallationApp(ctx context.Context, a InstallationApp, ev Event) ([]Connection, error)
	// DeleteInstallationApp removes a server's installation app with the
	// connections signed in with it (AppOrganization) and answers them.
	DeleteInstallationApp(ctx context.Context, serverID uuid.UUID, ev Event) ([]Connection, error)
	// InsertConnector: ErrConflict when the server is bound to
	// that scope already.
	InsertConnector(ctx context.Context, c Connector, ev Event) error
	// DeleteConnector removes a connector.
	DeleteConnector(ctx context.Context, id uuid.UUID, ev Event) error
	Connector(ctx context.Context, id uuid.UUID) (Connector, error)
	// Connectors lists the connectors of scope, of the owners named
	// (every owner for nil).
	Connectors(ctx context.Context, scope Scope, owners []uuid.UUID) ([]Connector, error)
	// RunConnectors lists the connectors of the organization and of the
	// scopes named.
	RunConnectors(ctx context.Context, s Run) ([]Connector, error)
	SetImport(ctx context.Context, id uuid.UUID, i Import, ev Event) error
	// TellRemoved tells Removed for a connector that is gone, so
	// whatever went with it goes; telling it again changes nothing more.
	TellRemoved(ctx context.Context, connectorID uuid.UUID) error
	// SaveConnection stores c in place of the connection of its server,
	// side and owner, if any, and returns the id it is stored under;
	// ErrAppGone when the app it signed in with is not there (an own app,
	// or a built-in connector's installation app with c's client), checked
	// under the app's lock, so a removal at the same time comes before or
	// after it, never in between.
	SaveConnection(ctx context.Context, c Connection, ev Event) (uuid.UUID, error)
	DeleteConnection(ctx context.Context, id uuid.UUID, ev Event) error
	// SetConnectionAccesses sets Connection.Accesses.
	SetConnectionAccesses(ctx context.Context, id uuid.UUID, accesses []string, ev Event) error
	Connection(ctx context.Context, id uuid.UUID) (Connection, error)
	// ConnectionOf is the connection of a server's side and owner to
	// account (empty for a remote server).
	ConnectionOf(ctx context.Context, serverID uuid.UUID, side Side, owner uuid.UUID, account string) (Connection, error)
	// Connections lists the connections of side, of the owners named
	// (every owner for nil).
	Connections(ctx context.Context, side Side, owners []uuid.UUID) ([]Connection, error)
	// RefreshConnection locks the connection, calls renew with it as
	// stored, and stores the connection renew returns, counting its
	// version up and stamping at; nil keeps it. It returns the connection
	// as stored afterwards. One refresh of a connection runs at a time, so
	// a rotating refresh token is used once.
	RefreshConnection(ctx context.Context, id uuid.UUID, at time.Time, renew func(stored Connection) (*Connection, error)) (Connection, error)
	// ServerConnections lists every connection to a server.
	ServerConnections(ctx context.Context, serverID uuid.UUID) ([]Connection, error)
	// GrantHeld reports whether a connection other than c holds the same
	// grant at the provider: the same subject with the same issuer and
	// client. False for a connection without a subject.
	GrantHeld(ctx context.Context, c Connection) (bool, error)
	// UnboundSeals are the remote connections whose tokens were sealed
	// before their seal was bound to their endpoints, each with its ID and
	// endpoints as the migration that lists them found them.
	// DropUnboundSeal takes one off.
	UnboundSeals(ctx context.Context) ([]Connection, error)
	DropUnboundSeal(ctx context.Context, id uuid.UUID) error
	// ErasePerson removes a person's own connectors, connections and
	// apps, and empties the calls that act as them or hold their words.
	ErasePerson(ctx context.Context, userID uuid.UUID) error
	CallStore
}

// Sealer seals tokens at rest, each bound to its connection; rho-kit's
// envelope.Box answers it: under the AI keys' pair for remote servers,
// under SECRETS_KEK for built-in connectors.
type Sealer interface {
	Seal(ctx context.Context, plain []byte, binding ...string) ([]byte, error)
	Open(ctx context.Context, sealed []byte, binding ...string) ([]byte, error)
}

// Caller is what a run needs of a server: its tools, a call, and the
// long job a call became. Remote answers it for MCP servers,
// internal/a2a for A2A agents; both reach out only
// through the egress guard (ADR 0013).
type Caller interface {
	// Tools lists the server's tools.
	Tools(ctx context.Context, e Endpoint) ([]RemoteTool, error)
	// CallTool calls one. With tasks it takes a task the server makes of
	// the call (an MCP task, an A2A task not finished yet) in place of
	// its result.
	CallTool(ctx context.Context, e Endpoint, name string, args map[string]any, tasks bool) (RemoteResult, error)
	// TaskStatus, TaskResult and CancelTask follow a task.
	TaskStatus(ctx context.Context, e Endpoint, id string) (RemoteTask, error)
	TaskResult(ctx context.Context, e Endpoint, id string) (RemoteResult, error)
	CancelTask(ctx context.Context, e Endpoint, id string) error
}

// Remote speaks to MCP servers and their authorization servers through
// the egress guard (ADR 0013); internal/mcp answers it.
// rho-kit's oauth2.Connector exchanges and refreshes the tokens, through
// the same guard.
type Remote interface {
	Caller
	// Authorization discovers how to sign in to the server at url: its
	// protected resource metadata, then its authorization server's.
	Authorization(ctx context.Context, url string) (Authorization, error)
	// Revoke revokes a token at c's revocation endpoint (RFC 7009).
	Revoke(ctx context.Context, c Connection, token string) error
	// Skills lists the skills of the Skills extension; ErrNoSkills when
	// the server does not declare it.
	Skills(ctx context.Context, e Endpoint) ([]RemoteSkill, error)
	// Read reads the bytes of each resource of uris, in one session.
	Read(ctx context.Context, e Endpoint, uris []string) ([][]byte, error)
}

// Authorization is how to sign in to a server.
type Authorization struct {
	Issuer                string
	AuthorizationEndpoint string
	TokenEndpoint         string
	// RevocationEndpoint is empty when the server names none.
	RevocationEndpoint string
	// Resource is the server's canonical URI, the resource indicator
	// tokens are bound to (RFC 8707).
	Resource string
	Scopes   []string
	// IssParameter says the authorization server sends iss with its
	// answer (RFC 9207).
	IssParameter bool
	// MetadataDocuments says it takes a client ID metadata document.
	MetadataDocuments bool
}

// Endpoint is a server's URL and the access token for it, empty for a
// server without sign-in. Depth is the place in a chain of agents the
// call goes out at: one more than the A2A hops before its run, which an
// A2A agent is told (MCP ignores it), so agents that call back stop at
// chat.MaxAgentDepth.
type Endpoint struct {
	URL   string
	Token string
	Depth int
}

// RemoteTool is a server's tool as it lists it.
type RemoteTool struct {
	Name        string
	Description string
	Schema      map[string]any
	ReadOnly    bool
	// Destructive says the server declares it destroys data
	// (destructiveHint true): a guarded action (docs/explanation/trust-rules.md).
	Destructive bool
}

// RemoteResult is what a tool returned: its text items, or the task the
// server made of the call.
type RemoteResult struct {
	Texts   []string
	IsError bool
	Task    *RemoteTask
	// UI is the A2UI form an embedded resource of the result carried
	// (A2UIMediaType), as the server sent it.
	UI []byte
}

// RemoteTask is an MCP task: its id, its status (working,
// input_required, completed, failed, canceled), the server's message,
// and how often to ask again.
type RemoteTask struct {
	ID        string
	Status    string
	Message   string
	PollEvery time.Duration
}

// RemoteSkill is an entry of the server's skills/list: its SKILL.md's
// URI, its frontmatter, and its files with their digests, unless the
// server generates it (Dynamic).
type RemoteSkill struct {
	URI         string
	Frontmatter map[string]any
	Dynamic     bool
	Files       []RemoteFile
}

// RemoteFile is a file of a skill: its URI, its SHA-256 digest
// ("sha256:<hex>") and its size in bytes.
type RemoteFile struct {
	URI    string
	Digest string
	Size   int64
}

// Scopes decide who manages what is bound to a scope and who hears of
// its changes, as for skills: the assistant module's skills answer it,
// which that module provides through the core (module.Core.Skills, Late),
// since it needs this one. Until then nothing is managed.
type Scopes = module.SkillScopes

// Skills stores the skills an import brings, as the person in ctx: the
// assistant module's skills answer it, provided with Scopes.
type Skills = module.SkillImports

// ImportedSkill is a skill an import read and verified, for the scope of
// its connector.
type ImportedSkill = module.ImportedSkill

// SkillFile is a file of a skill, by its path inside the skill.
type SkillFile = module.SkillFile

// Admins lists the enabled admins, who hear of the organization's
// connections; identity.Service answers it.
type Admins interface {
	AdminIDs(ctx context.Context) ([]uuid.UUID, error)
}

// Audit records the changes and calls of connectors.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Queue enqueues what the work role runs for the api: the import of a
// connector's skills, as the person who asked, the revocation of a remote
// server's tokens, and a workflow step's call of a remote server's tool;
// internal/jobs answers it.
type Queue interface {
	EnqueueImport(ctx context.Context, connectorID, requestedBy, keyID uuid.UUID) error
	// EnqueueRevoke has the work role, which alone opens a remote
	// server's tokens, revoke those of c, already deleted.
	EnqueueRevoke(ctx context.Context, c Connection) error
	// EnqueueCall has the work role make the call (Runtime.RunCall); once
	// for each yes, the digest it has its yes for, "" while it has none.
	EnqueueCall(ctx context.Context, callID uuid.UUID, yes string) error
}

// Late are the assistant module's skills as the core hands them on
// (module.Core.Skills), read at each call: that module needs this one,
// so it is built after it and provides them instead of being asked.
// Before it does, nobody manages a scope, nobody hears of a change, and
// an import stores no skill.
type Late func() module.Skills

var (
	_ Scopes = Late(nil)
	_ Skills = Late(nil)
)

func (l Late) scopes() Scopes {
	if l != nil {
		if s := l(); s != nil {
			return s
		}
	}
	return unbound{}
}

func (l Late) skills() Skills {
	if l != nil {
		if s := l(); s != nil {
			return s
		}
	}
	return noSkills{}
}

// Manages implements Scopes.
func (l Late) Manages(ctx context.Context, p identity.Principal, scope Scope, owner uuid.UUID) error {
	return l.scopes().Manages(ctx, p, scope, owner)
}

// Audience implements Scopes.
func (l Late) Audience(ctx context.Context, scope Scope, owner uuid.UUID) ([]string, error) {
	return l.scopes().Audience(ctx, scope, owner)
}

// OwnerOf implements Scopes.
func (l Late) OwnerOf(ctx context.Context, assistantID uuid.UUID) (*uuid.UUID, error) {
	return l.scopes().OwnerOf(ctx, assistantID)
}

// Bounds implements Skills.
func (l Late) Bounds() (int, int64) { return l.skills().Bounds() }

// Frontmatter implements Skills.
func (l Late) Frontmatter(content []byte) (map[string]any, error) {
	return l.skills().Frontmatter(content)
}

// Import implements Skills.
func (l Late) Import(ctx context.Context, in ImportedSkill) error { return l.skills().Import(ctx, in) }

// unbound are the scopes before the assistant module provides them:
// nobody manages any, and nobody hears of a change.
type unbound struct{}

// Manages implements Scopes.
func (unbound) Manages(context.Context, identity.Principal, Scope, uuid.UUID) error {
	return ErrForbidden
}

// Audience implements Scopes.
func (unbound) Audience(context.Context, Scope, uuid.UUID) ([]string, error) { return nil, nil }

// OwnerOf implements Scopes.
func (unbound) OwnerOf(context.Context, uuid.UUID) (*uuid.UUID, error) { return nil, ErrNotFound }

// noSkills are the skills before the assistant module provides them: an
// import stores none.
type noSkills struct{}

// Bounds implements Skills.
func (noSkills) Bounds() (int, int64) { return 0, 0 }

// Frontmatter implements Skills.
func (noSkills) Frontmatter([]byte) (map[string]any, error) { return nil, ErrInvalidInput }

// Import implements Skills.
func (noSkills) Import(context.Context, ImportedSkill) error { return ErrForbidden }
