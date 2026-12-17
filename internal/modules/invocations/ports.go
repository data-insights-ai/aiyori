// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"io"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store keeps the module's schema. InTx runs fn in one transaction.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// LockHolds takes chat.HoldsLock shared until the transaction ends,
	// so a hold committed before is seen and one after waits.
	LockHolds(ctx context.Context) error
	// LockRules takes the advisory locks of the rules l names until the
	// transaction ends (RuleLock), and refuses outside one.
	LockRules(ctx context.Context, l RuleLock) error

	OpenInvocation(ctx context.Context, i Invocation) error
	// CloseInvocation closes an open invocation with outcome at at; false
	// when it was closed or is none.
	CloseInvocation(ctx context.Context, id uuid.UUID, outcome Outcome, at time.Time) (bool, error)
	// CloseOpenOf closes every open invocation of agent with outcome at
	// at and says how many.
	CloseOpenOf(ctx context.Context, agent uuid.UUID, outcome Outcome, at time.Time) (int, error)
	// OpenHops are the hops of the agent's open invocations in channel.
	OpenHops(ctx context.Context, agent, channel uuid.UUID) ([]int, error)
	// OpenWithoutMembership are the agent's open invocations in channel
	// that are not a member's, oldest first.
	OpenWithoutMembership(ctx context.Context, agent, channel uuid.UUID) ([]Invocation, error)
	// CloseInvocationOfReply closes the open invocation whose reply is
	// reply with outcome at at and returns its id; false when there is none.
	CloseInvocationOfReply(ctx context.Context, reply uuid.UUID, outcome Outcome, at time.Time) (uuid.UUID, bool, error)
	// Rules are the workspace's switch, the channel's, its policy for
	// the agent and the yeses to it there.
	Rules(ctx context.Context, channel, agent uuid.UUID) (Rules, error)
	IssueHandle(ctx context.Context, h Handle) error
	// HandleOf is the invocation's handle; false for none.
	HandleOf(ctx context.Context, invocation uuid.UUID) (Handle, bool, error)
	// RetokenHandle gives the invocation's handle that has not ended the
	// token hash; false when it has none or it ended.
	RetokenHandle(ctx context.Context, invocation uuid.UUID, hash []byte) (bool, error)
	// Invocation is the invocation of id; ErrNotFound for none.
	Invocation(ctx context.Context, id uuid.UUID) (Invocation, error)
	// OpenExternalOf are the open invocations without membership of
	// external agents that the message asked, oldest first.
	OpenExternalOf(ctx context.Context, message uuid.UUID) ([]Invocation, error)
	// CloseOpenExternal closes with outcome the open invocations without
	// membership of external agents in scope, as EndHandles scopes their
	// handles; an empty scope closes none.
	CloseOpenExternal(ctx context.Context, scope HandleScope, outcome Outcome, at time.Time) ([]uuid.UUID, error)
	// CloseLapsed closes as timedOut the open external invocations whose
	// handle ended or expired by at.
	CloseLapsed(ctx context.Context, at time.Time) ([]uuid.UUID, error)
	// HandleByHash is the handle of the token hash and its invocation;
	// ErrNotFound for none.
	HandleByHash(ctx context.Context, hash []byte) (Handle, Invocation, error)
	// EndHandles ends the open handles of the invocations in scope at at
	// for reason, and says how many; an empty scope ends none.
	EndHandles(ctx context.Context, scope HandleScope, reason EndReason, at time.Time) (int, error)
	SetPolicy(ctx context.Context, p Policy) error
	SayYes(ctx context.Context, c Consent) error
	SwitchOff(ctx context.Context, s Switch) error
	ShowNotice(ctx context.Context, n Notice) error
	OptIn(ctx context.Context, e Envelope) error
	// EnvelopesOf are the envelope opt-ins of the agents that have one,
	// in one query for a list of users.
	EnvelopesOf(ctx context.Context, agents []uuid.UUID) ([]Envelope, error)
	// AccessChanged writes EventAccessChanged for the conversation,
	// SettingsChanged EventSettingsChanged and RuntimeChanged
	// EventRuntimeChanged for the agent, each in the transaction of the
	// change, and refuse to outside one.
	AccessChanged(ctx context.Context, channel uuid.UUID) error
	SettingsChanged(ctx context.Context) error
	RuntimeChanged(ctx context.Context, agent uuid.UUID) error
	// AddCost adds a hosted run's cost to the invocation of its reply.
	AddCost(ctx context.Context, reply uuid.UUID, cost float64) error

	// The operations' writes, each idempotent: Workspace is the
	// workspace's switch, off without a row; TurnOff keeps the first
	// switcher of a conversation already off; PutPolicy, PutNotice and
	// PutOptIn replace the row of their key; GiveYes keeps the first yes;
	// Withdraw never removes a yes a hold keeps erased. The removals say
	// whether there was a row.
	Workspace(ctx context.Context) (bool, error)
	SetWorkspace(ctx context.Context, on bool, at time.Time) error
	SwitchedOff(ctx context.Context, channel uuid.UUID) (bool, error)
	TurnOff(ctx context.Context, s Switch) error
	TurnOn(ctx context.Context, channel uuid.UUID) (bool, error)
	PutPolicy(ctx context.Context, p Policy) error
	RemovePolicy(ctx context.Context, channel, agent uuid.UUID) (bool, error)
	PoliciesIn(ctx context.Context, channel uuid.UUID) ([]Policy, error)
	GiveYes(ctx context.Context, c Consent) error
	Withdraw(ctx context.Context, channel, agent, member uuid.UUID) (bool, error)
	ConsentsIn(ctx context.Context, channel uuid.UUID) ([]Consent, error)
	NoticeOf(ctx context.Context, person, agent uuid.UUID) (Notice, bool, error)
	PutNotice(ctx context.Context, n Notice) error
	PutOptIn(ctx context.Context, e Envelope) error
	OptOut(ctx context.Context, agent uuid.UUID) (bool, error)
	// Log lists invocations newest first, after the invocation after (the
	// nil id from the newest), at most limit.
	Log(ctx context.Context, f LogFilter, after uuid.UUID, limit int) ([]Invocation, error)

	// AskedBy lists the person's invocations, oldest first.
	AskedBy(ctx context.Context, person uuid.UUID) ([]Invocation, error)
	// InvocationsOf lists the agents' invocations, oldest first.
	InvocationsOf(ctx context.Context, agents []uuid.UUID) ([]Invocation, error)
	ConsentsOf(ctx context.Context, person uuid.UUID) ([]Consent, error)
	PoliciesSetBy(ctx context.Context, person uuid.UUID) ([]Policy, error)
	SwitchesOffBy(ctx context.Context, person uuid.UUID) ([]Switch, error)
	NoticesOf(ctx context.Context, person uuid.UUID) ([]Notice, error)
	EnvelopesOptedInBy(ctx context.Context, person uuid.UUID) ([]Envelope, error)

	// ForgetAskers, ForgetPolicySetters and ForgetSwitchers put Nobody in
	// place of the people, except where held keeps them: a held
	// conversation, or anywhere for a custodian.
	ForgetAskers(ctx context.Context, people []uuid.UUID, held records.HeldScope) error
	ForgetPolicySetters(ctx context.Context, people []uuid.UUID, held records.HeldScope) error
	ForgetSwitchers(ctx context.Context, people []uuid.UUID, held records.HeldScope) error
	// EraseConsents deletes the people's yeses, except where held keeps
	// them, which it marks erased at at unless they are already.
	EraseConsents(ctx context.Context, people []uuid.UUID, held records.HeldScope, at time.Time) error
	// NamedPeople lists, by id after the cursor, the people the columns
	// above still name, for a demo instance's sweep (identity.ErasedSweep).
	NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// ForgetOptIns puts Nobody in place of the person who opted in; the
	// opt-in stays the agent's.
	ForgetOptIns(ctx context.Context, person uuid.UUID) error
	DeleteNotices(ctx context.Context, person uuid.UUID) error
	// ForgetAskersBefore puts Nobody in place of the askers of at most
	// limit invocations created before before, but those held keeps, and
	// says how many.
	ForgetAskersBefore(ctx context.Context, before time.Time, held records.HeldScope, limit int) (int, error)
}

// Holds reads what legal holds keep by conversation and person (chat's
// records.Service.HeldScope): a held conversation and a custodian keep
// what the module records there for the hold (ADR 0023). The caller
// holds Store.LockHolds in the transaction it reads them in.
type Holds func(ctx context.Context) (records.HeldScope, error)

// Owners names the agents a person owns (identity's assistants and
// personal service accounts), whose invocations their export holds.
type Owners interface {
	AgentsOwnedBy(ctx context.Context, person uuid.UUID) ([]uuid.UUID, error)
}

// Members says who of ids is in a conversation (chat's MembersAmong): an
// owner reads their agent's invocations only where they are a member.
type Members interface {
	MembersAmong(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Accounts tell which accounts are enabled and of which kind (identity):
// a channel's grant names an active service account or assistant.
type Accounts interface {
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// People tells which accounts are people and which guests (identity).
type People interface {
	PeopleOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	Guests(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Agents tell what the runtimes of service accounts are derived from
// and who owns them (identity), for a list of users in one read: an id
// that is no service account, or a keyless one, is left out, and its
// zero Agent is none.
type Agents interface {
	AgentsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Agent, error)
}

// Agent is a service account as Agents give it: its account without
// what other modules know (Webhook, OptedIn), and its owner, Nobody for
// the organization's.
type Agent struct {
	Account
	Owner uuid.UUID
}

// Webhooks tell the accounts' webhooks (integrations), for a list of
// users in one read; an account left out has none and is no
// integration's. Integrations needs this module, so it hands them over
// once it is built (Service.UseWebhooks); without them every service
// account is none.
type Webhooks interface {
	WebhooksOf(ctx context.Context, accounts []uuid.UUID) (map[uuid.UUID]Webhook, error)
}

// Assistants list the assistants the caller sees, by the assistant
// module's own rule (listAssistants), for the list of every agent.
// The assistant module needs this module, so it hands them over once it
// is built (Service.UseAssistants); without them no assistant is listed.
type Assistants interface {
	Visible(ctx context.Context) ([]Hosted, error)
	// VisibleOne is one of them by id (getAssistant); ErrNotFound for any
	// assistant the caller does not see and any other account.
	VisibleOne(ctx context.Context, id uuid.UUID) (Hosted, error)
}

// Hosted is an assistant as Assistants give it: Owner is Nobody for the
// organization's.
type Hosted struct {
	ID                    uuid.UUID
	DisplayName, Initials string
	Owner                 uuid.UUID
	Disabled              bool
}

// Webhook is an account's webhook: the host it sends to, empty without
// one, and whether the account is an integration's.
type Webhook struct {
	Host        string
	Integration bool
}

// Lines post the system message that a channel's owner set what an agent
// that is no member reads there (chat's PostAgentGrant, ADR 0040, "In a
// channel"): grant as Grant.Name says it, empty for the default again.
type Lines interface {
	PostAgentGrant(ctx context.Context, channel, agent uuid.UUID, grant string) error
}

// LogFilter narrows the log: to the agents of Agents unless it is nil,
// and to one conversation unless Channel is the nil id.
type LogFilter struct {
	Agents  []uuid.UUID
	Channel uuid.UUID
}

// Ports are what the service needs.
type Ports struct {
	Store   Store
	Holds   Holds
	Owners  Owners
	Members Members
	People  People
	Agents  Agents
	// Accounts tell which agent a channel's grant may name; without them
	// SetPolicy refuses every one.
	Accounts Accounts
	// Channels give the operations the conversation the caller reads.
	Channels Channels
	// Lines record a channel's grant for an agent in its history; without
	// them a grant changes without a line.
	Lines Lines
	// Webhooks are set late, by integrations (UseWebhooks).
	Webhooks Webhooks
	// Assistants are set late, by the assistant module (UseAssistants).
	Assistants Assistants
	// Erasures tell the retention sweep which accounts are erased
	// (identity's records); without them ForgetErased refuses.
	Erasures identity.Erasures
	// Demo: identity deletes erased demo visitors for good, so the sweep
	// also looks for the ids it no longer knows (identity.ErasedSweep).
	Demo bool
	// ErasedPage is how many erased accounts ForgetErased forgets in one
	// transaction; 0 is identity.ErasedPage.
	ErasedPage int
	// Caps count invocations against the caps; nil limiters cap nothing.
	Caps Caps
	// CapSizes are the caps' sizes the admins read (Settings).
	CapSizes CapSizes
	// Random makes read handles' tokens; nil reads crypto/rand.
	Random io.Reader
	// Now is the clock; nil reads time.Now.
	Now func() time.Time
}

// Rules are what a conversation allows an agent that is no member:
// whether the workspace's switch for mention without membership is on
// (off by default), whether the conversation turned it off, the channel
// owners' grant for the agent (nil for none) and the yeses to it.
type Rules struct {
	Workspace, SwitchedOff bool
	Policy                 *Grant
	// Yeses are the members' consents to the agent there, of a direct or
	// group conversation.
	Yeses []Yes
}
