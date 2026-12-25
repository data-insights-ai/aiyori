// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/history"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Definitions are the workflows the runs belong to; the module's
// workflows.Service answers it.
type Definitions interface {
	// List returns a channel's workflows as the caller reads them: its
	// own and the workspace workflows its labels bring, as they stand
	// there.
	List(ctx context.Context, channelID uuid.UUID) ([]workflows.Workflow, error)
	// Access returns a workflow the caller reads and whether they manage it.
	Access(ctx context.Context, id uuid.UUID) (workflows.Workflow, identity.Principal, bool, error)
	// AccessIn is Access for a workflow as it runs in a channel: a
	// workspace workflow in a channel its label is on, for whoever reads
	// that channel.
	AccessIn(ctx context.Context, id, channelID uuid.UUID) (workflows.Workflow, identity.Principal, bool, error)
	// AccessRuns is AccessIn for the runs a workflow has in a channel,
	// whether or not its label is still on it.
	AccessRuns(ctx context.Context, id, channelID uuid.UUID) (workflows.Workflow, identity.Principal, bool, error)
	// Pause disables a workflow without a caller, for a cause from at.
	Pause(ctx context.Context, w workflows.Workflow, reason string, at time.Time) error
	// ToLiving are the notices whose person was not erased.
	ToLiving(ctx context.Context, notices []notify.Request) ([]notify.Request, error)
	// Effective is the workspace's policy as it applies, checking no caller.
	Effective(ctx context.Context) (workflows.Policy, error)
	// ForChannel is the policy as it applies in a channel, its limits
	// narrowed by the channel's own, checking no caller.
	ForChannel(ctx context.Context, channelID uuid.UUID) (workflows.Policy, error)
	// Confirmed reports whether version's calls send without asking: its
	// owner confirmed it in a browser session, for a workspace workflow an
	// admin did.
	Confirmed(ctx context.Context, w workflows.Workflow, version int) (bool, error)
	// Confirmer is who confirms a version's calls, zero when nobody may.
	Confirmer(ctx context.Context, w workflows.Workflow, version int) (uuid.UUID, error)
}

// Chat is what runs need of conversations, for the caller in the context;
// chat's service and its messages and channels parts answer it.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	// Autonomy is what the channel lets automation do.
	Autonomy(ctx context.Context, channelID uuid.UUID) (identity.Autonomy, error)
	// Message gives a message's metadata; its text comes from Bodies.
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
	// Deletions tells of each of ids that is stored whether someone deleted
	// it; one retention removed is missing. It checks no caller.
	Deletions(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error)
	// Messages and Replies list a channel's messages and a thread's
	// replies older than before, newest first: what an agent step's
	// assistant read before its answer, which a record step hands the
	// record as material.
	Messages(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	Replies(ctx context.Context, rootID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	// Readable is nil when the person may read the channel, checking no
	// caller.
	Readable(ctx context.Context, userID, channelID uuid.UUID) error
	// MemberIDs are a channel's members, checking no caller.
	MemberIDs(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	// InteractionAnswers lists the answers to the caller's own message's
	// buttons; UpdateInteraction closes them.
	InteractionAnswers(ctx context.Context, messageID, after uuid.UUID, limit int) (chat.Page[chat.InteractionAnswer], error)
	UpdateInteraction(ctx context.Context, messageID uuid.UUID, change chat.InteractionChange) (chat.MessageView, error)
	Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error)
	// OpenDirect is the caller's direct conversation with others, made the
	// first time.
	OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error)
	AddMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error)
	// AdmitMember adds an account to a channel, checking no caller: a
	// workspace workflow's account joins a channel its label is on, which
	// the engine checked (Labels.PlaceLabels).
	AdmitMember(ctx context.Context, channelID, userID uuid.UUID) error
	// DropMember takes an account out of a channel, checking no caller.
	DropMember(ctx context.Context, channelID, userID uuid.UUID) error
	// WakeAssistant opens an assistant's answer no message asked for,
	// checking no caller (chat's wake).
	WakeAssistant(ctx context.Context, r wake.Request) error
	// CancelAnswer ends the open answer a run's agent step opened,
	// checking no caller; ErrForbidden for any other answer.
	CancelAnswer(ctx context.Context, replyID, runID, by uuid.UUID) (chat.Message, error)
}

// Labels are where a workspace workflow runs, checking no caller (chat's
// labels part, ADR 0037 "A label as a place"): the engine starts runs
// there and never lists them to anyone. A direct, archived or encrypted
// channel is never among them.
type Labels interface {
	// PlaceLabels are the labels on a channel that may be a place.
	PlaceLabels(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	// Places are the channels with a label that may be places.
	Places(ctx context.Context, labelID uuid.UUID) ([]uuid.UUID, error)
}

// Accounts rebuilds a workflow's owner as they are now and keeps the
// service accounts workflows post as; identity answers it.
type Accounts interface {
	// PrincipalOf returns the account as it would authenticate now, an
	// error when it is disabled.
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
	// ActiveOf returns those of ids whose accounts are enabled.
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	// CreateWorkflowAccount makes a service account that never holds a
	// key, by the caller, which only the module acts as.
	CreateWorkflowAccount(ctx context.Context, displayName string) (identity.User, error)
	DisableIntegrationAccount(ctx context.Context, accountID uuid.UUID) error
	// Guests are those of ids that are guests, LanguageOf the language of
	// what an account is told.
	Guests(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	LanguageOf(ctx context.Context, userID uuid.UUID) (string, error)
}

// Audit records what runs did; the audit service is one.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Invocations log a command that works everywhere as an invocation of
// its workflow's account (ADR 0040), as its registered command was: Fire
// refuses one past the chain of agents' depth, and the firing stays open
// while the answer posts, so the answer counts its hops, until
// CommandDelivered. The integrations module answers it, which holds the
// registered commands' invocations.
type Invocations interface {
	FireCommand(ctx context.Context, id, agent, asker, channel uuid.UUID) (bool, error)
	CommandDelivered(ctx context.Context, id uuid.UUID, delivered bool) error
}

// noInvocations lets every firing out, in tests without the module.
type noInvocations struct{}

func (noInvocations) FireCommand(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}

func (noInvocations) CommandDelivered(context.Context, uuid.UUID, bool) error { return nil }

// Entries is what the recordChanged trigger reads of a channel's record;
// the memory module's facade answers it.
type Entries interface {
	// Entry reads one entry for a caller who reads its channel;
	// memory.ErrNotFound for anyone else.
	Entry(ctx context.Context, id uuid.UUID) (memory.Entry, error)
	// FollowUpsDue lists a channel's open entries in effect of kind that
	// name a person, whose time (a question's taking effect, an action
	// item's due date) is in [from, to), checking no caller.
	FollowUpsDue(ctx context.Context, channelID uuid.UUID, kind memory.Kind, from, to time.Time, after uuid.UUID, limit int) ([]memory.Entry, error)
}

// Documents are a channel's documents as the trigger reads them and the
// document step writes them, each for the caller; the documents module's
// service answers it.
type Documents interface {
	// Document reads one without its text for a caller who reads its
	// channel; documents.ErrNotFound for anyone else.
	Document(ctx context.Context, id uuid.UUID) (documents.Document, error)
	// ChannelDocument is the document a channel shows first,
	// documents.ErrNotFound without one; OpenChannelDocumentIn creates it
	// then.
	ChannelDocument(ctx context.Context, channelID uuid.UUID) (documents.Document, error)
	OpenChannelDocumentIn(ctx context.Context, channelID uuid.UUID, run documents.Run) (documents.Document, error)
	// Blocks are a document's, by whose names Edit changes it.
	Blocks(ctx context.Context, id uuid.UUID) ([]documents.Block, error)
	// CreateDocument and Edit write once for the id they are given.
	CreateDocument(ctx context.Context, in documents.NewDocument) (documents.Text, documents.Edited, error)
	Edit(ctx context.Context, in documents.NewEdit) (documents.Edited, error)
}

// Connectors makes a step's call of a connector's tool; the connectors
// module answers it, which holds the connections and says what a call
// needs a yes for.
type Connectors interface {
	StartCall(ctx context.Context, in connectors.NewCall) error
	CallOf(ctx context.Context, id uuid.UUID) (connectors.Call, error)
	AllowCall(ctx context.Context, id uuid.UUID, digest string, guests bool) error
	EndCall(ctx context.Context, id uuid.UUID) error
	TitleOf(ctx context.Context, serverID uuid.UUID) (string, error)
}

// DataSets are what the dataset steps fill; the datasets module answers
// it.
type DataSets interface {
	// Fill writes a step's rows as the workflow's owner in ctx, or keeps
	// them until a person accepts them (Filled.Waits).
	Fill(ctx context.Context, in datasets.Fill) (datasets.Filled, error)
	// Withdraw takes back a first write that waits under a step's effect
	// id, whose run ended without it.
	Withdraw(ctx context.Context, effectID uuid.UUID) error
	// RunFailed keeps on the data sets a workflow fills that its run,
	// begun at began, failed before it wrote; one written since is left.
	RunFailed(ctx context.Context, workflowID uuid.UUID, began time.Time) error
	history.DataSets
}
