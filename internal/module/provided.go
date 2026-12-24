// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"iter"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// What a module provides to the modules that need it, bound late on the
// core (Provides, Work, Core): the needing module is built first, so it
// cannot be asked for them.

// Agents are the hosted agents (assistants), by the rules of the module
// that hosts them (the assistant module), for the invocations module's
// /agents (Provides.Agents, Core.Agents): the ones the caller sees, and
// creating, reading, changing, disabling one and what it can do. That
// module needs the invocations module, so it provides them instead of
// being asked for them. The settings travel as the contract has them.
type Agents interface {
	Visible(ctx context.Context) ([]HostedAgent, error)
	// VisibleOne is one of them by id; false for any assistant the caller
	// does not see and any other account.
	VisibleOne(ctx context.Context, id uuid.UUID) (HostedAgent, bool, error)
	// CreateHosted, ChangeHosted and SetHostedDisabled are createAgent,
	// updateAgent, disableAgent and enableAgent of a hosted agent, by the
	// rules the assistant operations had.
	CreateHosted(ctx context.Context, name string, owner api.AgentOwner, settings api.HostedAgentSettings) (api.HostedAgent, error)
	ChangeHosted(ctx context.Context, id uuid.UUID, change api.HostedAgentChange) (api.HostedAgent, error)
	SetHostedDisabled(ctx context.Context, id uuid.UUID, disabled bool) (api.HostedAgent, error)
	// HostedCapabilities is what one can do asked by the caller, as
	// mentioned in channel unless it is the nil id.
	HostedCapabilities(ctx context.Context, id, channel uuid.UUID) (api.HostedAgentCapabilities, error)
}

// HostedAgent is an assistant as Agents give it: Owner is the nil id for
// the organization's; Settings are its settings as the contract has
// them, which every read of a hosted agent shows.
type HostedAgent struct {
	ID                    uuid.UUID
	DisplayName, Initials string
	Owner                 uuid.UUID
	Disabled              bool
	Settings              *api.HostedAgent
}

// Webhooks tell the accounts' webhooks (the integrations module's
// Provides.Webhooks, Core.Webhooks), for a list of accounts in one read:
// the invocations module derives an agent's runtime from them. An account
// left out has none and is no integration's.
type Webhooks interface {
	WebhooksOf(ctx context.Context, accounts []uuid.UUID) (map[uuid.UUID]Webhook, error)
}

// Webhook is an account's webhook: the host it sends to, empty without
// one, and whether the account is an integration's.
type Webhook struct {
	Host        string
	Integration bool
}

// Systems tell which of ids are accounts a module runs for a connection
// of the workspace, a meeting feed's (Provides.Systems, Core.Systems), in
// one read.
type Systems interface {
	SystemAccountsAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// SkillScope is what a skill or a connector is bound to: the
// organization, a channel, a person or an assistant (the connectors
// module's connectors.Scope).
type SkillScope string

// SkillScopes decide who manages what is bound to a scope and who hears
// of a change there: the assistant module's skills answer them, for the
// connectors module (Skills).
type SkillScopes interface {
	Manages(ctx context.Context, p identity.Principal, scope SkillScope, owner uuid.UUID) error
	Audience(ctx context.Context, scope SkillScope, owner uuid.UUID) ([]string, error)
	// OwnerOf is the person who owns an assistant, nil for the
	// organization's. It checks no caller: call it only after Manages.
	OwnerOf(ctx context.Context, assistantID uuid.UUID) (*uuid.UUID, error)
}

// SkillImports store the skills an import brings, as the person in ctx.
type SkillImports interface {
	// Bounds are the most files and bytes a skill may have.
	Bounds() (files int, size int64)
	// Frontmatter is the frontmatter of a SKILL.md.
	Frontmatter(content []byte) (map[string]any, error)
	// Import stores one, and refuses one whose name is taken in the
	// scope or that is no valid skill, each with the refusal its caller
	// asked for (the provider maps its own errors to it).
	Import(ctx context.Context, in ImportedSkill) error
}

// ImportedSkill is a skill an import read and verified, for the scope of
// its connector.
type ImportedSkill struct {
	Scope       SkillScope
	OwnerID     uuid.UUID
	ConnectorID uuid.UUID
	// URI is its SKILL.md's at the server.
	URI   string
	Files []SkillFile
}

// SkillFile is a file of a skill, by its path inside the skill.
type SkillFile struct {
	Path    string
	Content []byte
}

// Skills are the assistant module's skills as the connectors module uses
// them (Provides.Skills, Work.Skills, Core.Skills).
type Skills interface {
	SkillScopes
	SkillImports
}

// Builtin is a provider compiled into Aiyori that a module offers the
// connectors module (Provides.Builtins, Core.Builtins): the google
// module's Google. Its catalog entry is its Entry, which the connectors
// module writes once the api runs; a person connects one or more
// accounts to it with the installation's OAuth app or one of their own,
// and its tools act with those connections in the api, where the app's
// secret and the provider's code are.
type Builtin interface {
	// Entry is its catalog entry, which the code that provides it is the
	// one source of.
	Entry() BuiltinEntry
	// App is the OAuth app of client at the provider, returning to
	// redirect, asking for accesses besides what the account granted
	// before and for the address of the account, preselecting account
	// when it is not empty.
	App(ctx context.Context, redirect string, accesses []string, account string, client BuiltinClient) (BuiltinApp, error)
	// Granted are the accesses a grant's scopes (the token answer's
	// scope) hold.
	Granted(scopes string) []string
	// Account is the account a token answer of clientID is for, as the
	// provider confirmed it (Google's ID token).
	Account(t *xoauth2.Token, clientID string) (BuiltinAccount, error)
	// Tools are its tools' specs, each with the access it needs.
	Tools() []BuiltinTool
	// Groups word its tools' groups for an assistant's model.
	Groups() []ToolGroup
	// Call calls one for the person who asked; the input's account (an
	// address of theirs) picks the connection, their first one that
	// holds the access when it is empty. The result names the account it
	// read.
	Call(ctx context.Context, at AssistantToolContext, name string, input jsontext.Value) (ToolResult, error)
}

// BuiltinEntry is a built-in connector's catalog entry. ID stays the
// same for good: the connections and apps reference it. Accesses are
// what a person may grant at consent.
type BuiltinEntry struct {
	ID                       uuid.UUID
	Name, Title, Description string
	Accesses                 []string
}

// BuiltinApp is a built-in connector's OAuth app: its authorization
// server with the client, its secret, the redirect and the scopes to ask
// for, and where its tokens are revoked (RFC 7009).
type BuiltinApp struct {
	Provider   oauth2.Provider
	Revocation string
}

// BuiltinAccount is an account at a built-in connector's provider: the
// address a person knows it by, and the provider's stable id of it
// (OpenID Connect's subject), which stays when the address changes.
type BuiltinAccount struct {
	Address string
	Subject string
}

// BuiltinClient is the OAuth client a built-in connector's app signs in
// with: the installation's, or a person's own when Own is set.
type BuiltinClient struct {
	ID     string
	Secret string
	Own    bool
}

// BuiltinTool is a built-in connector's tool: its one spec, which
// assistants and Aiyori's MCP server share, and the access a connection
// must hold for it.
type BuiltinTool struct {
	AssistantTool
	Access string
}

// ErrCopySourceGone: the source a copy read was deleted before it was
// marked copied, so there is nothing to copy.
var ErrCopySourceGone = errors.New("module: the copied source is gone")

// CopySource is what a source of the upgrade's copies is (docs/explanation/workflows.md,
// "Rollback widens nothing"): gone (""), not copied yet, copied and
// firing after a rollback (active), or copied and firing nothing then
// (paused: a paused webhook or rule, a command that became its
// workflow's endpoint). A copied recurring task has no pause: it is
// there (active) or gone.
type CopySource string

// The states of a copied source.
const (
	CopySourceGone     CopySource = ""
	CopySourceUncopied CopySource = "uncopied"
	CopySourceActive   CopySource = "active"
	CopySourcePaused   CopySource = "paused"
	// CopySourcePrivileged is active and reaching hosts admins listed as
	// internal: a webhook an admin made.
	CopySourcePrivileged CopySource = "privileged"
)

// Copies is what the assistant module hands the workflows module on the
// upgrade to 0.5.0 (Provides.Copies, docs/adr/0037-workflows.md,
// "Integrations, event rules and recurring tasks become workflows"): its
// event rules and recurring tasks not copied yet, each by id after
// after. The workflows module marks a source copied and stores a workflow
// of the same id in one transaction, from when on only the workflow fires
// it. It checks no caller.
type Copies interface {
	UncopiedRules(ctx context.Context, after uuid.UUID, limit int) ([]CopiedRule, error)
	UncopiedTasks(ctx context.Context, after uuid.UUID, limit int) ([]CopiedTask, error)
	// MarkCopied marks a rule or a task copied while it is as the copy read
	// it (CopiedRule.Read, CopiedTask.Read); false when it changed since,
	// or was marked before; ErrCopySourceGone when it is gone.
	MarkCopied(ctx context.Context, id uuid.UUID, read string) (bool, error)
	// CopiedSources are the rules and tasks marked copied, paused or not,
	// by id after after. CopySource says what the rule or task of id is;
	// SetCopySource makes it so: active resumes a rule, paused pauses it
	// and deletes a task, gone deletes either, each marked copied. Another
	// id is gone and changes nothing.
	CopiedSources(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	CopySource(ctx context.Context, id uuid.UUID) (CopySource, error)
	SetCopySource(ctx context.Context, id uuid.UUID, to CopySource) error
}

// CopiedRule is a channel's event rule as the copy reads it: Kind is
// message, file, member, question or actionItem; CreatedBy is zero once
// its creator was erased.
type CopiedRule struct {
	ID, ChannelID, AgentID, CreatedBy, SenderID uuid.UUID
	Name, Kind, Pattern, Instruction            string
	Words                                       []string
	AfterMinutes                                int
	Paused                                      bool
	// Read is what the copy read of it, for MarkCopied.
	Read string
}

// CopiedTask is a person's recurring task of their own agent: it
// runs at RunAt's time of day in TimeZone, daily, on weekdays or weekly
// on RunAt's weekday.
type CopiedTask struct {
	ID, AgentID, UserID uuid.UUID
	Instruction, Repeat string
	TimeZone            string
	RunAt               time.Time
	// ChannelID is the channel the task reads as its person, which its
	// workflow's agent step reads too (reads); zero for none.
	ChannelID uuid.UUID
	// Bounded is a task a workflow cannot run as it ran: set with a key,
	// which bounds what its agent reads, or by an agent without the
	// person's yes.
	Bounded bool
	// Read is what the copy read of it, for MarkCopied.
	Read string
}

// JobKinds registers the workers of a module's Jobs, without what they
// work with, in the work role, whose client leads: River's rescuer, which
// runs there, retries a job whose api was killed only when it knows its
// kind, and discards it otherwise. The registry gets no queue of theirs, so
// the work role never runs one.
type JobKinds func(*periodic.Registry)

// Jobs is one River queue the api works: never leading, so the work
// role's client keeps the periodic jobs.
type Jobs struct {
	Queue      string
	MaxWorkers int
	// Register adds the queue's workers (periodic.AddWorker).
	Register func(*periodic.Registry)
	// Use hands the module the client it inserts its jobs with.
	Use func(*river.Client[pgx.Tx])
}

func (j Jobs) complete() bool {
	return j.Queue != "" && j.MaxWorkers > 0 && j.Register != nil && j.Use != nil
}

// Held is what a module keeps of held conversations outside their messages
// (Provides.Held), which a legal hold's export holds as one JSON Lines file
// of each conversation (docs/explanation/legal-holds.md). It checks no
// caller; the holds module does.
type Held interface {
	// HeldFile names the file, x.jsonl, the same for every conversation.
	HeldFile() string
	// HeldConversations lists the conversations the module may hold
	// something of that hold covers, beside those chat names.
	HeldConversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error)
	// HeldItems goes through what hold covers of the conversation, in a
	// fixed order, behind the item whose Cursor is after ("" from the
	// start); a conversation without any has no file. It ends with its
	// first error.
	HeldItems(ctx context.Context, hold chat.Hold, conversation uuid.UUID, after string) iter.Seq2[HeldItem, error]
}

// HeldItem is one line of a Held's file.
type HeldItem struct {
	// Value is marshaled as the line.
	Value any
	// Cursor is where HeldItems goes on after it. A module whose items may
	// be many gives each one, and the export then splits the file into
	// parts, x-00000.jsonl and on; without, it is one file.
	Cursor string
	// People are the accounts it names, which the export describes; zero
	// ids are none.
	People []uuid.UUID
}
