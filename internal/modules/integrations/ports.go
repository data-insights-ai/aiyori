// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store keeps integrations and their deliveries; internal/postgres
// implements it.
type Store interface {
	WorkflowStore

	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes a realtime event; only inside InTx.
	Emit(ctx context.Context, e Event) error
	// Notify asks notify for notifications (a paused webhook's channel
	// owners); only inside InTx.
	Notify(ctx context.Context, m notify.Message) error

	InsertIntegration(ctx context.Context, i Integration) error
	IntegrationByID(ctx context.Context, id uuid.UUID) (Integration, error)
	// IntegrationsOfChannel lists a channel's webhooks, oldest first.
	IntegrationsOfChannel(ctx context.Context, channelID uuid.UUID) ([]Integration, error)
	OutgoingOfChannel(ctx context.Context, channelID uuid.UUID) ([]Integration, error)
	// WebhooksCreatedBy lists the webhooks an account created, by id.
	WebhooksCreatedBy(ctx context.Context, creatorID uuid.UUID) ([]Integration, error)
	// WorkingWebhooks lists the unprivileged webhooks that are not paused,
	// by id.
	WorkingWebhooks(ctx context.Context) ([]Integration, error)
	// Commands lists the slash commands by name.
	Commands(ctx context.Context) ([]Integration, error)
	CommandByName(ctx context.Context, name string) (Integration, error)
	// UpdateIntegration stores the URL, trigger words, description, argument
	// hint and visibility.
	UpdateIntegration(ctx context.Context, i Integration) error
	// PauseWebhook stores when a webhook paused and whom the pause told,
	// if it still works, is not privileged and creator still created it;
	// false when it did not pause.
	PauseWebhook(ctx context.Context, id uuid.UUID, at time.Time, notified []uuid.UUID, creator uuid.UUID) (bool, error)
	// UpdateSecret stores a new token hash or secret salt.
	UpdateSecret(ctx context.Context, id uuid.UUID, tokenHash, salt []byte) error
	DeleteIntegration(ctx context.Context, id uuid.UUID) error
	// AccountWebhooks lists every service account's webhook, by id.
	AccountWebhooks(ctx context.Context) ([]Integration, error)
	// AccountWebhookOf is the webhook of a service account; ErrNotFound
	// when it has none.
	AccountWebhookOf(ctx context.Context, accountID uuid.UUID) (Integration, error)
	// IsIntegrationAccount reports whether an account posts for an
	// integration; an account webhook's account does not.
	IsIntegrationAccount(ctx context.Context, accountID uuid.UUID) (bool, error)
	// AccountWebhooksOf and IntegrationAccountsAmong are AccountWebhookOf
	// and IsIntegrationAccount for a list of accounts, in one query each.
	AccountWebhooksOf(ctx context.Context, accountIDs []uuid.UUID) ([]Integration, error)
	IntegrationAccountsAmong(ctx context.Context, accountIDs []uuid.UUID) ([]uuid.UUID, error)
	// Uncopied lists the incoming and outgoing webhooks and commands the
	// upgrade has not copied into a workflow yet, by id after after
	// (ADR 0037).
	Uncopied(ctx context.Context, after uuid.UUID, limit int) ([]Integration, error)
	// CopiedSources lists the copied ones, paused or not, by id after after;
	// PauseCopied pauses one, marked copied.
	CopiedSources(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	PauseCopied(ctx context.Context, id uuid.UUID, at time.Time) error
	// RetireCopiedCommand makes a copied command its workflow's endpoint.
	RetireCopiedCommand(ctx context.Context, id uuid.UUID, at time.Time) error
	// LockUncopied locks an integration for a change through its own
	// operations: ErrCopied (an ErrConflict) when the upgrade copied it, as
	// its workflow's row now, ErrNotFound when there is none. Only inside
	// InTx.
	LockUncopied(ctx context.Context, id uuid.UUID) error
	// MarkCopiedAsRead marks i copied only while it is as the copy read it;
	// false when it changed meanwhile, or was marked before.
	MarkCopiedAsRead(ctx context.Context, i Integration, at time.Time) (bool, error)
	// ResumeCopied marks a webhook or command copied and resumes a webhook
	// as by, as the release before's own resume, and returns the pause it
	// ended and whom that told, read under the row's lock (none for a
	// command, which keeps its pause); RestoreCopiedCommand
	// makes a retired copied command a command again, with the visibility
	// it was copied with. A webhook keeps reaching internal hosts only with
	// mayReachInternal.
	ResumeCopied(ctx context.Context, id, by uuid.UUID, mayReachInternal bool, at time.Time) (EndedPause, error)
	RestoreCopiedCommand(ctx context.Context, id uuid.UUID) error

	// InsertDelivery stores d; false when the message was queued for the
	// integration before.
	InsertDelivery(ctx context.Context, d Delivery) (bool, error)
	// PendingDeliveries counts the integration's pending deliveries.
	PendingDeliveries(ctx context.Context, integrationID uuid.UUID) (int, error)
	// ClaimDue takes up to limit pending deliveries due at now of no busy
	// integration, counts an attempt for each and leases them until
	// leaseUntil (their NextAttemptAt), skipping rows another worker is
	// claiming.
	ClaimDue(ctx context.Context, now, leaseUntil time.Time, limit int, busy []uuid.UUID) ([]Delivery, error)
	// FinishDelivery stores the outcome of an attempt if d is still pending
	// under lease; else it returns batchworker.ErrLeaseLost. A delivery that is gone
	// (its integration was deleted) is no error.
	FinishDelivery(ctx context.Context, d Delivery, lease time.Time) error
	// Deliveries lists an integration's deliveries older than the cursor
	// id, newest first.
	Deliveries(ctx context.Context, integrationID, before uuid.UUID, limit int) ([]Delivery, error)
	// DeleteDeliveriesBefore removes finished deliveries created before t.
	DeleteDeliveriesBefore(ctx context.Context, t time.Time) (int64, error)
}

// Chat is what integrations do in conversations; chat.Service answers it.
// Every call acts for the principal in ctx: the caller, or an
// integration's account (asAccount).
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	Members(ctx context.Context, channelID uuid.UUID) ([]chat.Member, error)
	AddMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error)
	RemoveMember(ctx context.Context, channelID, userID uuid.UUID) error
	// DropMember removes an integration's account without a caller, for
	// the webhooks of a deleted account (RemoveWebhooksOf).
	DropMember(ctx context.Context, channelID, userID uuid.UUID) error
	Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error)
	// CanPost checks a post as the caller, before a command's URL is
	// called for it.
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	// Message gives a message's metadata; its text comes from BodyReader.
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	// InChannel refuses a thread that is not one of the channel.
	InChannel(ctx context.Context, channelID, root uuid.UUID) error
	Upload(ctx context.Context, channelID uuid.UUID, in chat.Upload) (chat.Attachment, error)
	UpdateChannel(ctx context.Context, id uuid.UUID, change channels.ChannelChange) (chat.ChannelView, error)
	// InteractionAnswerOf is an answer to the account's own message.
	InteractionAnswerOf(ctx context.Context, messageID, userID uuid.UUID) (chat.InteractionAnswer, error)
	// UpdateInteraction changes or closes the account's own message.
	UpdateInteraction(ctx context.Context, messageID uuid.UUID, change chat.InteractionChange) (chat.MessageView, error)
}

// Polls says whether the caller in ctx may create polls, as chat holds a
// poll to it (chat's polls part): the menu lists /poll only then.
type Polls interface {
	MayCreate(ctx context.Context) (bool, error)
}

// BodyReader gives the text an outgoing webhook sends; chat.Service.Bodies
// answers it and refuses end-to-end encrypted channels
// (docs/adr/0006-end-to-end-encryption.md).
type BodyReader interface {
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
}

// Accounts disables the service accounts integrations post as
// when an integration goes, and tells of the service account an
// account webhook sends for; the identity service answers it.
type Accounts interface {
	DisableIntegrationAccount(ctx context.Context, accountID uuid.UUID) error
	// ServiceAccount is a service account, disabled ones too;
	// identity.ErrNotFound for any other id and for a workflow's, which
	// has no webhook.
	ServiceAccount(ctx context.Context, id uuid.UUID) (identity.User, error)
	// MayChangeWebhook refuses the caller setting or rotating the
	// account's webhook unless as issuing it a key: from a fresh browser
	// session, and a person's account by its owner while the workspace
	// lets them create one (identity.ErrSignInAgain, ErrForbidden).
	MayChangeWebhook(ctx context.Context, accountID uuid.UUID) error
	// KeyReads reports whether one of the account's live API keys may
	// read the conversation (chat:read, no channel limit that leaves it
	// out).
	KeyReads(ctx context.Context, accountID, channelID uuid.UUID) (bool, error)
}

// Sealer seals bearer tokens at rest, each bound to its integration and
// URL; rho-kit's envelope.Box under SECRETS_KEK answers it.
type Sealer interface {
	Seal(ctx context.Context, plain []byte, binding ...string) ([]byte, error)
	Open(ctx context.Context, sealed []byte, binding ...string) ([]byte, error)
}

// Sender sends requests outside under the egress rules (ADR 0013); an
// address the rules refuse fails with an error wrapping egress.ErrBlocked.
type Sender interface {
	Send(ctx context.Context, r egress.Request) (egress.Response, error)
}

// Fetcher downloads the files an incoming webhook names, under the egress
// rules, at most chat.MaxAttachmentSize each.
type Fetcher interface {
	Fetch(ctx context.Context, url string) (egress.File, error)
}

// Hosts answers whether a host and port are on the workspace's list of
// internal hosts, which identity keeps (internal/identity/hosts) and the
// egress client enforces; integrations only read it.
type Hosts interface {
	HostAllowed(ctx context.Context, host string, port int) (bool, error)
}

// Limiter bounds how often a key may act; rho-kit's keyed rate limiter
// satisfies it.
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// unlimited is the Limiter when none is configured, in tests.
type unlimited struct{}

func (unlimited) Allow(context.Context, string) (bool, time.Duration, error) { return true, 0, nil }

// EndedPause is a webhook's pause a resume ended: when it began (nil for
// none) and whom it told.
type EndedPause struct {
	At   *time.Time
	Told []uuid.UUID
}
