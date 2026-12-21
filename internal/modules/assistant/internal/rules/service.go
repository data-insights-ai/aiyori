// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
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
	// RulesOf returns a channel's rules, oldest first.
	RulesOf(ctx context.Context, channelID uuid.UUID) ([]Rule, error)
	Rule(ctx context.Context, id uuid.UUID) (Rule, error)
	// InsertRule stores r; assistant.ErrConflict when its channel has a
	// rule of that name or limit rules already, counted with the insert.
	InsertRule(ctx context.Context, r Rule, limit int, ev assistant.Event) error
	// UpdateRule stores r's changeable fields when the rule is still as
	// read at readAt; assistant.ErrConflict otherwise, or for a taken name.
	UpdateRule(ctx context.Context, r Rule, readAt time.Time, ev assistant.Event) error
	DeleteRule(ctx context.Context, id uuid.UUID, ev assistant.Event) error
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

// Audit records the changes of rules.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service works on.
type Ports struct {
	Store     Store
	Chat      Chat
	Accounts  Accounts
	Record    Record
	Reminders Reminders
	Audit     Audit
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
	audit     Audit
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
		audit: p.Audit, logger: p.Logger, perHour: perHour, now: p.Now,
	}
}

// Rules lists a channel's rules for whoever reads it, each marked
// whether the caller may change it.
func (s *Service) Rules(ctx context.Context, channelID uuid.UUID) ([]Rule, error) {
	p, c, err := s.reader(ctx, channelID)
	if err != nil {
		return nil, err
	}
	list, err := s.store.RulesOf(ctx, channelID)
	if err != nil {
		return nil, err
	}
	manageable := manager(p, c) == nil
	for i := range list {
		list[i].Manageable = manageable
	}
	return list, nil
}

// Create stores a rule of a channel the caller manages, for an enabled
// assistant that is a member of it.
func (s *Service) Create(ctx context.Context, r Rule) (Rule, error) {
	p, err := s.manages(ctx, r.ChannelID)
	if err != nil {
		return Rule{}, err
	}
	if r, err = r.normalized(); err != nil {
		return Rule{}, err
	}
	if err := s.checkAccounts(ctx, r); err != nil {
		return Rule{}, err
	}
	now := s.now()
	r.ID, r.CreatedBy, r.CreatedAt, r.UpdatedAt = uuid.NewV7(), p.UserID, now, now
	if err := s.store.InsertRule(ctx, r, MaxPerChannel, changed(r)); err != nil {
		return Rule{}, err
	}
	s.record(ctx, audit.AssistantEventRuleCreated, r)
	r.Manageable = true
	return r, nil
}

// Update changes, pauses or resumes a rule of a channel the caller
// manages; its kind, assistant and sender stay.
func (s *Service) Update(ctx context.Context, id uuid.UUID, c Change) (Rule, error) {
	read, err := s.managed(ctx, id)
	if err != nil {
		return Rule{}, err
	}
	if read.Copied {
		return Rule{}, errCopied
	}
	if !read.UpdatedAt.Equal(c.Version) {
		return Rule{}, fmt.Errorf("%w: version: the rule changed meanwhile; read it again", assistant.ErrConflict)
	}
	next, err := c.apply(read).normalized()
	if err != nil {
		return Rule{}, err
	}
	next.UpdatedAt = s.now()
	if err := s.store.UpdateRule(ctx, next, read.UpdatedAt, changed(next)); err != nil {
		return Rule{}, err
	}
	s.record(ctx, audit.AssistantEventRuleUpdated, next)
	next.Manageable = true
	return next, nil
}

// Delete removes a rule of a channel the caller manages.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	r, err := s.managed(ctx, id)
	if err != nil {
		return err
	}
	if r.Copied {
		return errCopied
	}
	if err := s.store.DeleteRule(ctx, id, changed(r)); err != nil {
		return err
	}
	s.record(ctx, audit.AssistantEventRuleDeleted, r)
	return nil
}

// errCopied: a rule the upgrade copied is changed as its workflow, whose
// source follows it; a change here would fire after a rollback what the
// workflow does not, or be undone.
var errCopied = fmt.Errorf("%w: the upgrade to 0.5.0 made this rule a workflow; change the workflow", assistant.ErrConflict)

// managed reads a rule of a channel the caller manages; one of a channel
// they do not read is assistant.ErrNotFound.
func (s *Service) managed(ctx context.Context, id uuid.UUID) (Rule, error) {
	r, err := s.store.Rule(ctx, id)
	if err != nil {
		return Rule{}, err
	}
	if _, err := s.manages(ctx, r.ChannelID); err != nil {
		return Rule{}, err
	}
	return r, nil
}

// reader is the caller and the channel they read.
func (s *Service) reader(ctx context.Context, channelID uuid.UUID) (identity.Principal, chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, chat.ChannelView{}, err
	}
	c, err := s.chat.Channel(ctx, channelID)
	if chat.Unreadable(err) {
		return identity.Principal{}, chat.ChannelView{}, assistant.ErrNotFound
	}
	return p, c, err
}

// manages checks that the caller manages the channel's rules.
func (s *Service) manages(ctx context.Context, channelID uuid.UUID) (identity.Principal, error) {
	p, c, err := s.reader(ctx, channelID)
	if err != nil {
		return identity.Principal{}, err
	}
	return p, manager(p, c)
}

// manager lets a channel's owners and the workspace's admins manage its
// rules: a run a rule starts is paid by the channel side. A direct
// conversation is its people's own, and an encrypted one never reaches a
// model (ADR 0006).
func manager(p identity.Principal, c chat.ChannelView) error {
	if c.Kind == chat.KindDirect || c.Encrypted {
		return invalid("channelId", "a channel that is not direct or end-to-end encrypted")
	}
	if c.Role != chat.RoleOwner && !p.ActsAsAdmin() {
		return assistant.ErrForbidden
	}
	return nil
}

// checkAccounts checks that the rule's assistant is an enabled assistant
// and a member of the channel, and that its sender is no assistant: an
// assistant's message never fires a rule.
func (s *Service) checkAccounts(ctx context.Context, r Rule) error {
	ids := []uuid.UUID{r.AssistantID}
	if r.SenderID != (uuid.UUID{}) {
		ids = append(ids, r.SenderID)
	}
	kinds, err := s.accounts.Kinds(ctx, ids)
	if err != nil {
		return err
	}
	active, err := s.accounts.ActiveOf(ctx, []uuid.UUID{r.AssistantID})
	if err != nil {
		return err
	}
	if kinds[r.AssistantID] != identity.KindAssistant || !slices.Contains(active, r.AssistantID) {
		return invalid("agentId", "an enabled assistant")
	}
	if r.SenderID != (uuid.UUID{}) && (kinds[r.SenderID] == "" || kinds[r.SenderID] == identity.KindAssistant) {
		return invalid("senderId", "a person or a service account; an assistant's message fires no rule")
	}
	if !s.member(ctx, r.AssistantID, r.ChannelID) {
		return fmt.Errorf("%w: agentId: the assistant is no member of the channel", assistant.ErrConflict)
	}
	// A rule shows whom it fires on to everyone who reads the channel, so
	// it names only a member: never someone the channel's readers should
	// not learn of, nor one whose messages never reach it.
	if r.SenderID != (uuid.UUID{}) && !s.member(ctx, r.SenderID, r.ChannelID) {
		return fmt.Errorf("%w: senderId: the sender is no member of the channel", assistant.ErrConflict)
	}
	return nil
}

// member reports whether the account is a member of the channel, read
// as that account.
func (s *Service) member(ctx context.Context, userID, channelID uuid.UUID) bool {
	c, err := s.chat.Channel(actingAs(ctx, userID), channelID)
	return err == nil && c.Role != ""
}

// changed is the realtime event of a change of r: the channel's members
// refetch its rules.
func changed(r Rule) assistant.Event {
	return assistant.Event{
		Type: assistant.EventRuleUpdated, ID: r.ID, Scope: "channel", OwnerID: r.ChannelID,
		Topics: []string{chat.ChannelTopic(r.ChannelID)},
	}
}

// record audits a change of a rule by what it matches on, never its
// instruction.
func (s *Service) record(ctx context.Context, action audit.Action, r Rule) {
	p, _ := identity.PrincipalFrom(ctx)
	s.audit.Record(ctx, audit.Entry{
		Action: action, Target: "assistant-event-rules/" + r.ID.String(), Actor: p.UserID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{
			"channel": r.ChannelID.String(), "assistant": r.AssistantID.String(), "name": r.Name, "kind": string(r.Kind),
			"words": strings.Join(r.Words, ","), "pattern": r.Pattern, "sender": senderOf(r),
			"afterMinutes": strconv.Itoa(r.AfterMinutes), "paused": strconv.FormatBool(r.Paused),
		},
	})
}

func senderOf(r Rule) string {
	if r.SenderID == (uuid.UUID{}) {
		return ""
	}
	return r.SenderID.String()
}

// actingAs acts as the account: as the assistant, as its runs do, or
// as a person, to see what they read.
func actingAs(ctx context.Context, id uuid.UUID) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{UserID: id, Role: identity.RoleMember})
}
