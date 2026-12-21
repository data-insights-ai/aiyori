// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules

import (
	"context"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// Store keeps the rules and what they fired on; internal/modules/assistant/internal/postgres
// implements it. A lookup that finds nothing returns assistant.ErrNotFound.
// Each change writes its event (assistant.Event) in its transaction.
type Store interface {
	// InsertRule stores r; assistant.ErrConflict when its channel has a
	// rule of that name or limit rules already, counted with the insert.
	InsertRule(ctx context.Context, r Rule, limit int, ev assistant.Event) error
	// ActiveRules returns a channel's rules of kinds that are not paused.
	ActiveRules(ctx context.Context, channelID uuid.UUID, kinds []Kind) ([]Rule, error)
	// FollowUpRules returns up to limit follow-up rules not paused, by id
	// after the cursor.
	FollowUpRules(ctx context.Context, after uuid.UUID, limit int) ([]Rule, error)
	// Fire records that the rule acted on subject at; false when it did
	// before. Unfire takes it back.
	Fire(ctx context.Context, ruleID, subjectID uuid.UUID, at time.Time) (bool, error)
	Unfire(ctx context.Context, ruleID, subjectID uuid.UUID) error
	// RulesOfPerson returns the rules a person created or that name them
	// as sender; ErasePerson deletes those that name them as sender, makes
	// the others name no creator and drops the firings on them.
	RulesOfPerson(ctx context.Context, userID uuid.UUID) ([]Rule, error)
	ErasePerson(ctx context.Context, userID uuid.UUID) error
	// VisitorRules returns the rules a visitor created and those of
	// channels; DeleteRules deletes rules by id, with their firings, and
	// writes evs.
	VisitorRules(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) ([]Rule, error)
	DeleteRules(ctx context.Context, ids []uuid.UUID, evs []assistant.Event) error
	// TakeRun records an answer a rule of the channel opens at, unless
	// limit were opened since: false then. Counting and recording are one
	// step, so a burst on several replicas opens no more. PruneRuns drops
	// what was recorded up to before.
	TakeRun(ctx context.Context, channelID uuid.UUID, at, since time.Time, limit int) (bool, error)
	PruneRuns(ctx context.Context, before time.Time) error
}

// Chat is what the rules need of conversations; *chat.Service is one.
// Each read acts for the caller in the context: the rule's assistant when
// matching, so a rule fires only on what its assistant may read.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
	WakeAssistant(ctx context.Context, r wake.Request) error
}

// Accounts tells what an account is and whether it is enabled; the
// identity service answers it.
type Accounts interface {
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Record lists the open items of a channel's record a follow-up reminds
// of; the memory service answers it.
type Record interface {
	FollowUpsDue(ctx context.Context, channelID uuid.UUID, kind memory.Kind, from, to time.Time, after uuid.UUID, limit int) ([]memory.Entry, error)
}

// Reminders reminds a person for the calling assistant; the reminders
// service answers it.
type Reminders interface {
	RemindFor(ctx context.Context, person, keyID uuid.UUID, in reminders.NewReminder) (reminders.Reminder, error)
}

// Ports are what the service works on.
type Ports struct {
	Store     Store
	Chat      Chat
	Accounts  Accounts
	Record    Record
	Reminders Reminders
	Logger    *slog.Logger
	// Now is the clock, time.Now when nil.
	Now func() time.Time
}

// Service manages a channel's event rules and fires them. Everyone who
// reads a channel lists its rules; its owners and the workspace's admins
// change them, not in a direct or end-to-end encrypted conversation. A
// rule of a channel the caller does not read answers
// assistant.ErrNotFound.
type Service struct {
	store     Store
	chat      Chat
	accounts  Accounts
	entries   Record
	reminders Reminders
	logger    *slog.Logger
	// perHour bounds the answers rules open in a channel an hour.
	perHour int
	now     func() time.Time
}

// NewService returns the service on its ports; perHour is
// AI_EVENT_RULE_RUNS_PER_CHANNEL_PER_HOUR.
func NewService(p Ports, perHour int) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Logger == nil {
		p.Logger = slog.New(slog.DiscardHandler)
	}
	return &Service{
		store: p.Store, chat: p.Chat, accounts: p.Accounts, entries: p.Record, reminders: p.Reminders,
		logger: p.Logger, perHour: perHour, now: p.Now,
	}
}

// changed is the realtime event of a change of r: the channel's members
// refetch its rules.
func changed(r Rule) assistant.Event {
	return assistant.Event{
		Type: assistant.EventRuleUpdated, ID: r.ID, Scope: "channel", OwnerID: r.ChannelID,
		Topics: []string{chat.ChannelTopic(r.ChannelID)},
	}
}

// actingAs acts as the account: as the assistant, as its runs do, or
// as a person, to see what they read.
func actingAs(ctx context.Context, id uuid.UUID) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{UserID: id, Role: identity.RoleMember})
}
