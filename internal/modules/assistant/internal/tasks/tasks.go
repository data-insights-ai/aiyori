// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// TaskKind is what an assistant does later.
type TaskKind string

// The kinds of an assistant's task.
const (
	// KindFollowUp: the assistant runs again in a thread at a time, with
	// an instruction it stored, as if mentioned there.
	KindFollowUp TaskKind = "followUp"
	// KindRecurring: a person's own assistant runs on a schedule with the
	// person's permissions and answers in their direct conversation.
	KindRecurring TaskKind = "recurring"
	// KindConnector: a connector's call its server turned into a long job
	// (an MCP task), followed in the thread until its result is in.
	KindConnector TaskKind = "connector"
)

// Repeat is how often a recurring task runs, at the time of day of its
// first run in its time zone.
type Repeat string

// The repeats of a recurring task.
const (
	RepeatDaily    Repeat = "daily"
	RepeatWeekdays Repeat = "weekdays"
	RepeatWeekly   Repeat = "weekly"
)

// Bounds of what assistants keep; like the person's, they protect the
// database from a runaway model, not people from planning.
const (
	// MaxTasks is how many follow-ups, tasks and long jobs one person has
	// pending at once.
	MaxTasks = 100
	// MaxPerAssistant is how many follow-ups, tasks and long jobs one
	// assistant has pending at once, for everyone together.
	MaxPerAssistant = 1000
	// MaxFollowUpDepth ends a chain of follow-ups, each set by the run the
	// one before woke, so an assistant cannot keep itself running.
	MaxFollowUpDepth = 3
	// maxInstruction bounds an instruction, in characters.
	maxInstruction = 2000
	// maxStatus bounds a long job's progress line, in characters.
	maxStatus = 500
)

// AssistantTask is something an assistant does later, for UserID: the
// person who asked (a follow-up, a long job) or the owner of the task.
type AssistantTask struct {
	ID          uuid.UUID
	Kind        TaskKind
	AssistantID uuid.UUID
	UserID      uuid.UUID
	// KeyID is the API key UserID asked with, zero for a browser session:
	// a run it wakes does no more than that key may, and none once it is
	// revoked (ADR 0009).
	KeyID uuid.UUID
	// ChannelID and ThreadRootID are where a follow-up and a long job
	// answer; for a recurring task ChannelID is the channel it reads as
	// its owner, zero for none.
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	// Asked is how the run that set a follow-up was asked; it keeps that
	// run's scopes and payer (wake.Request).
	Asked       chat.Asking
	Instruction string
	// Depth is how many follow-ups in a row led to a follow-up: 1 for one
	// a run that was not woken set, zero for the other kinds.
	Depth int
	// AgentDepth is the place in a chain of agents of the run that set a
	// follow-up or a recurring task (assistant.MaxAgentDepth), which the
	// run it wakes keeps: zero for a run a person asked.
	AgentDepth int
	// Guests says a long job was started beside a guest (ADR 0019): its
	// follow-up signs in as that run did, with the channel's own
	// connection only (runs.RunScope.Guests).
	Guests bool
	// RunAt is when a follow-up or a task's next run is due; zero for a
	// long job.
	RunAt    time.Time
	Repeat   Repeat
	TimeZone string
	// AttemptID and ClaimedUntil are the round's claim (ClaimAssistantTask).
	AttemptID    uuid.UUID
	ClaimedUntil time.Time
	// A long job: the answer that shows it, the connector's server and
	// tool, the MCP task's id, its last progress, and whether someone
	// canceled it (the work role then cancels the MCP task).
	ReplyID   uuid.UUID
	ServerID  uuid.UUID
	Tool      string
	RemoteID  string
	Status    string
	Canceled  bool
	CreatedAt time.Time
	// SetByRun is the run that set a follow-up or a recurring task, whose
	// grant the api checks before it grants a wake the person's module
	// tools; PersonSet marks a recurring task the person set through the
	// API, which the work role cannot write.
	SetByRun  uuid.UUID
	PersonSet bool
	// ConfirmedBy is the person who confirmed in a card the call of an
	// assistant that set it, zero when none was asked or a rule let it
	// through: only a confirmed or a person-set instruction counts as the
	// person's own words to the run it wakes (ADR 0031).
	ConfirmedBy uuid.UUID
	// Copied: the upgrade to 0.5.0 copied a recurring task into a workflow,
	// which runs it and is changed in its place (ADR 0037).
	Copied bool
	// Withheld says the listing left out what another person's item does
	// and where (AssistantTasks).
	Withheld bool
}

// NewFollowUp is what an assistant sets a follow-up with.
type NewFollowUp struct {
	For          uuid.UUID
	KeyID        uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	Asked        chat.Asking
	Instruction  string
	At           time.Time
	// Depth is the follow-up's place in a chain: 1 when set by a run
	// that no follow-up woke, else one more than the wake's (wakes.Wake).
	Depth int
	// AgentDepth is the setting run's place in a chain of agents.
	AgentDepth int
	// RunID is the run that sets it (AssistantTask.SetByRun).
	RunID uuid.UUID
	// ConfirmedBy is AssistantTask.ConfirmedBy.
	ConfirmedBy uuid.UUID
}

// NewRecurring is a person's recurring task of their own assistant.
type NewRecurring struct {
	For         uuid.UUID
	KeyID       uuid.UUID
	ChannelID   uuid.UUID
	Instruction string
	First       time.Time
	Repeat      Repeat
	TimeZone    string
	// AgentDepth is the setting run's place in a chain of agents.
	AgentDepth int
	// RunID is the run that sets it, zero when the owner sets it themself.
	RunID uuid.UUID
	// ConfirmedBy is AssistantTask.ConfirmedBy.
	ConfirmedBy uuid.UUID
}

// NewLongJob is a connector's long job an assistant follows.
type NewLongJob struct {
	For          uuid.UUID
	KeyID        uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	Asked        chat.Asking
	ReplyID      uuid.UUID
	ServerID     uuid.UUID
	Tool         string
	RemoteID     string
	Status       string
	// Guests: the run that started it had a guest in its conversation.
	Guests bool
}

// assistantCaller is the calling assistant: these are set by an
// assistant's run, never by a person (who has their own reminders).
func (s *Service) assistantCaller(ctx context.Context) (identity.User, error) {
	p, err := caller(ctx)
	if err != nil {
		return identity.User{}, err
	}
	account, err := s.Accounts.AssistantAccount(ctx, p.UserID)
	if err != nil {
		return identity.User{}, fmt.Errorf("%w: only an assistant sets this", ErrForbidden)
	}
	return account, nil
}

// FollowUp stores a follow-up of the calling assistant for the person
// who asked it, in the thread it answers in, where it must be able to
// post now. The assistant module names that person and place from the
// run, never from the model's words.
func (s *Service) FollowUp(ctx context.Context, in NewFollowUp) (AssistantTask, error) {
	a, err := s.assistantCaller(ctx)
	if err != nil {
		return AssistantTask{}, err
	}
	text, err := instruction(in.Instruction)
	if err != nil {
		return AssistantTask{}, err
	}
	if in.Depth < 1 || in.Depth > MaxFollowUpDepth {
		return AssistantTask{}, fmt.Errorf("%w: at most %d follow-ups in a row; answer now instead", ErrInvalidInput, MaxFollowUpDepth)
	}
	if err := s.when("at", in.At); err != nil {
		return AssistantTask{}, err
	}
	if err := s.Chat.CanPost(ctx, in.ChannelID, chat.NewMessage{ThreadRootID: in.ThreadRootID}); err != nil {
		return AssistantTask{}, err
	}
	t := AssistantTask{
		ID: uuid.NewV7(), Kind: KindFollowUp, AssistantID: a.ID, UserID: in.For, KeyID: in.KeyID, ChannelID: in.ChannelID,
		ThreadRootID: in.ThreadRootID, Asked: in.Asked, Instruction: text, Depth: in.Depth, AgentDepth: in.AgentDepth, RunAt: in.At, CreatedAt: s.Now(),
		SetByRun: in.RunID, ConfirmedBy: in.ConfirmedBy,
	}
	return t, s.insertTask(ctx, t)
}

// Recurring stores a recurring task of the calling assistant for its
// owner, who alone may have one: it runs with their permissions and is
// paid as their own use. The channel it reads must be one they may read
// that holds text on the server.
func (s *Service) Recurring(ctx context.Context, in NewRecurring) (AssistantTask, error) {
	a, err := s.assistantCaller(ctx)
	if err != nil {
		return AssistantTask{}, err
	}
	return s.recurring(ctx, a, in, false)
}

// SetRecurring stores a recurring task of one of the caller's own
// assistants for them, as the assistant would (Recurring): the web app
// offers a morning summary so when a person sets their assistant up. The
// task answers in a direct conversation: a key limited to channels sets
// none, and a key needs chat:write, which the task's run needs too.
// Someone else's assistant answers ErrNotFound.
func (s *Service) SetRecurring(ctx context.Context, assistantID uuid.UUID, in NewRecurring) (AssistantTask, error) {
	p, err := caller(ctx)
	if err != nil {
		return AssistantTask{}, err
	}
	if p.Limited() {
		return AssistantTask{}, fmt.Errorf("%w: a key limited to channels sets no recurring task", ErrForbidden)
	}
	if !p.Allows(identity.ScopeChatWrite) {
		return AssistantTask{}, fmt.Errorf("%w: the task answers in a direct conversation, which needs chat:write", ErrForbidden)
	}
	a, err := s.Accounts.AssistantAccount(ctx, assistantID)
	if err != nil || a.OwnerID == nil || *a.OwnerID != p.UserID {
		return AssistantTask{}, ErrNotFound
	}
	in.For, in.KeyID, in.RunID = p.UserID, p.KeyID, uuid.UUID{}
	return s.recurring(ctx, a, in, true)
}

// recurring stores in as a recurring task of the assistant a for its owner;
// personSet when the owner set it themself (AssistantTask.PersonSet).
func (s *Service) recurring(ctx context.Context, a identity.User, in NewRecurring, personSet bool) (AssistantTask, error) {
	if a.OwnerID == nil || *a.OwnerID != in.For {
		return AssistantTask{}, fmt.Errorf("%w: only a person's own assistant runs tasks for them", ErrForbidden)
	}
	text, err := instruction(in.Instruction)
	if err != nil {
		return AssistantTask{}, err
	}
	if in.Repeat != RepeatDaily && in.Repeat != RepeatWeekdays && in.Repeat != RepeatWeekly {
		return AssistantTask{}, fmt.Errorf("%w: repeat: daily, weekdays or weekly", ErrInvalidInput)
	}
	if _, err := time.LoadLocation(in.TimeZone); err != nil || len(in.TimeZone) > 64 {
		return AssistantTask{}, fmt.Errorf("%w: timeZone: an IANA time zone", ErrInvalidInput)
	}
	if err := s.when("first", in.First); err != nil {
		return AssistantTask{}, err
	}
	if in.ChannelID != (uuid.UUID{}) {
		if err := s.ownerReads(ctx, in.For, in.KeyID, in.ChannelID); err != nil {
			return AssistantTask{}, err
		}
	}
	t := AssistantTask{
		ID: uuid.NewV7(), Kind: KindRecurring, AssistantID: a.ID, UserID: in.For, KeyID: in.KeyID, ChannelID: in.ChannelID,
		Asked: chat.AskedByDirect, Instruction: text, RunAt: in.First, Repeat: in.Repeat, TimeZone: in.TimeZone, AgentDepth: in.AgentDepth, CreatedAt: s.Now(),
		SetByRun: in.RunID, PersonSet: personSet, ConfirmedBy: in.ConfirmedBy,
	}
	return t, s.insertTask(ctx, t)
}

// ownerReads checks that a person, with the key they asked with, may
// read a channel that holds text.
func (s *Service) ownerReads(ctx context.Context, owner, keyID, channelID uuid.UUID) error {
	p, err := s.Accounts.PrincipalOf(ctx, owner, keyID)
	if err == nil {
		p, err = p.Doing(identity.ScopeChatRead)
	}
	if err != nil {
		return err
	}
	c, err := s.Chat.Channel(identity.WithPrincipal(ctx, p), channelID)
	if err != nil {
		return err
	}
	if c.Encrypted {
		return chat.ErrEncrypted
	}
	return nil
}

// FollowLongJob stores a connector's long job the calling assistant
// started in a run for the person who asked, with the answer that shows
// it; the work role follows it.
func (s *Service) FollowLongJob(ctx context.Context, in NewLongJob) (AssistantTask, error) {
	a, err := s.assistantCaller(ctx)
	if err != nil {
		return AssistantTask{}, err
	}
	if in.RemoteID == "" || len(in.RemoteID) > 500 || len(in.Tool) > 200 {
		return AssistantTask{}, fmt.Errorf("%w: a long job's id and tool", ErrInvalidInput)
	}
	t := AssistantTask{
		ID: uuid.NewV7(), Kind: KindConnector, AssistantID: a.ID, UserID: in.For, KeyID: in.KeyID, ChannelID: in.ChannelID,
		ThreadRootID: in.ThreadRootID, Asked: in.Asked, ReplyID: in.ReplyID, ServerID: in.ServerID, Tool: in.Tool,
		RemoteID: in.RemoteID, Status: status(in.Status), CreatedAt: s.Now(), Guests: in.Guests,
	}
	return t, s.insertTask(ctx, t)
}

// insertTask stores t within the person's and the assistant's bounds.
func (s *Service) insertTask(ctx context.Context, t AssistantTask) error {
	owner := s.ownerOf(ctx, t.AssistantID)
	return s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		if err := withinBounds(ctx, tx, t.UserID, t.AssistantID); err != nil {
			return err
		}
		taskEvents(events, t, owner)
		return tx.InsertAssistantTask(ctx, t)
	})
}

// withinBounds refuses one more task of the person or the assistant past
// their bounds. The reminders an assistant sets have their own
// (reminders.MaxPerAssistant).
func withinBounds(ctx context.Context, tx Store, userID, assistantID uuid.UUID) error {
	n, err := tx.CountAssistantTasksOf(ctx, userID)
	if err != nil {
		return err
	}
	if n >= MaxTasks {
		return fmt.Errorf("%w: at most %d follow-ups, tasks and long jobs at once", ErrConflict, MaxTasks)
	}
	tasks, err := tx.CountAssistantTasksBy(ctx, assistantID)
	if err != nil {
		return err
	}
	if tasks >= MaxPerAssistant {
		return fmt.Errorf("%w: an assistant keeps at most %d pending items", ErrConflict, MaxPerAssistant)
	}
	return nil
}

func instruction(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" || utf8.RuneCountInString(text) > maxInstruction || !utf8.ValidString(text) {
		return "", fmt.Errorf("%w: instruction: 1 to %d characters", ErrInvalidInput, maxInstruction)
	}
	return text, nil
}

// status is a long job's progress line as it is kept: cut to maxStatus.
func status(raw string) string {
	text := strings.TrimSpace(raw)
	if !utf8.ValidString(text) {
		return ""
	}
	if r := []rune(text); len(r) > maxStatus {
		return string(r[:maxStatus])
	}
	return text
}
