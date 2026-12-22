// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package personal is the assistant module's part of a person's data
// (docs/adr/0016-retention-and-personal-data.md): what its services keep of
// a person, read through narrow ports, and their fields of the export.
package personal

import (
	"context"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// Runs is the assistants' record of runs; sandbox.RunRecords answers it.
// Forget returns how many runs a legal hold keeps naming the person;
// ForgetErased makes them name nobody once no hold keeps them.
type Runs interface {
	RunsBy(ctx context.Context, requestedBy uuid.UUID) iter.Seq2[runs.Run, error]
	Forget(ctx context.Context, requestedBy uuid.UUID) (int, error)
	ForgetBefore(ctx context.Context, before time.Time) (int, error)
	ForgetErased(ctx context.Context) (int, error)
}

// AIKeys is billing's part; this package adapts the billing service.
type AIKeys interface {
	PersonalKeys(ctx context.Context, userID uuid.UUID) ([]AIKey, error)
	ErasePerson(ctx context.Context, userID uuid.UUID) error
}

// AIRule is one of the rules a person set for assistants in their direct
// conversations, as the export shows it.
type AIRule struct {
	Name      string
	Action    string
	Tools     []string
	Targets   []string
	Pattern   string
	MaxChars  int
	Priority  int
	Mode      string
	CreatedAt time.Time
	// Level and the rest are a trust rule's (docs/explanation/trust-rules.md); Level empty for
	// any other rule.
	Level                         string
	ChannelID                     uuid.UUID
	Unattended                    bool
	CallsPerHour, ExternalPerHour int
	ExpiresAt                     *time.Time
}

// AIEventRule is a channel's event rule as a person's export shows it:
// one they created, or one that fires on their messages (NamesMe).
type AIEventRule struct {
	ChannelID    uuid.UUID
	AssistantID  uuid.UUID
	Name         string
	Kind         string
	Words        []string
	Pattern      string
	Instruction  string
	AfterMinutes int
	CreatedByMe  bool
	NamesMe      bool
	Paused       bool
	CreatedAt    time.Time
}

// AIRules is the assistants' rules part: a person's own rules, the tool
// calls they were asked to confirm and the channels' event rules that
// name them; this package adapts the hooks and event rules services.
// EraseRules removes the person from all of them. EraseVisitorRules
// deletes, for a demo visitor, the event rules it created and every rule
// of the channels it created, which its erasure retires.
type AIRules interface {
	RulesOf(ctx context.Context, userID uuid.UUID) ([]AIRule, []runs.Confirmation, error)
	EventRulesOf(ctx context.Context, userID uuid.UUID) ([]AIEventRule, error)
	EraseRules(ctx context.Context, userID uuid.UUID) error
	EraseVisitorRules(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) error
}

// Skills are the assistants' skills a person owns; this package adapts
// the skills service.
type Skills interface {
	PersonalSkills(ctx context.Context, userID uuid.UUID) ([]Skill, error)
	EraseSkillsOf(ctx context.Context, userID uuid.UUID) error
	// PersonalProposals are the skill proposals of runs the person asked,
	// and those for their own skills; EraseProposalsOf deletes them.
	PersonalProposals(ctx context.Context, userID uuid.UUID) ([]SkillProposal, error)
	EraseProposalsOf(ctx context.Context, userID uuid.UUID) error
}

// Summaries are the summaries assistants keep of conversations over their
// budget; internal/app passes the assistants' store.
type Summaries interface {
	PersonSummaries(ctx context.Context, personID, channelID uuid.UUID) ([]summaries.Summary, error)
	DeletePersonSummaries(ctx context.Context, personID, channelID uuid.UUID) (int, error)
	ExpireSummaries(ctx context.Context, e records.Expiry) (int, error)
}

// Workspaces are the assistants' workspace files a person's runs wrote
// last (docs/explanation/agent-tools.md#the-workspace): their export, erasure and retention.
type Workspaces interface {
	FilesOf(ctx context.Context, person uuid.UUID) ([]workfiles.ExportedFile, error)
	EraseFilesOf(ctx context.Context, person uuid.UUID) error
	ExpireFiles(ctx context.Context, e records.Expiry) (int, error)
}

// AnswerRating is a person's rating of an assistant's answer, as the
// export shows it.
type AnswerRating struct {
	AnswerID    uuid.UUID
	AssistantID uuid.UUID
	// Version is the assistant's version that answered; 0 for unknown.
	Version int
	Helpful bool
	Reason  string
	RatedAt time.Time
}

// AssistantVersion is a saved version of a person's own assistant.
type AssistantVersion struct {
	AssistantID  uuid.UUID
	Version      int
	Provider     string
	Model        string
	Instructions string
	Browser      bool
	Workspace    bool
	Web          bool
	CreatedAt    time.Time
}

// EvaluationSet is the example questions of a person's own assistant.
type EvaluationSet struct {
	ID          uuid.UUID
	AssistantID uuid.UUID
	Name        string
	Questions   []string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// EvaluationSide is one compared side: a saved version, or a candidate
// (Version 0) with its instructions.
type EvaluationSide struct {
	Version      int
	Provider     string
	Model        string
	Instructions string
}

// EvaluationAnswer is one side's answer to one question.
type EvaluationAnswer struct {
	Question     int
	Side         int
	Text         string
	State        string
	Problem      string
	InputTokens  int
	OutputTokens int
	CostUSD      float64
}

// Evaluation compares two versions of a person's own assistant.
type Evaluation struct {
	ID          uuid.UUID
	AssistantID uuid.UUID
	// SetID is zero once the set was deleted.
	SetID      uuid.UUID
	SetName    string
	Questions  []string
	Sides      [2]EvaluationSide
	State      string
	CreatedAt  time.Time
	FinishedAt *time.Time
	Answers    []EvaluationAnswer
}

// AssistantFeedback is what a person's own assistants keep of their
// writing, every saved version, the sets and the evaluations, and when
// the person started the evaluations still counted for their hourly
// limit, of any assistant.
type AssistantFeedback struct {
	Versions         []AssistantVersion
	Sets             []EvaluationSet
	Evaluations      []Evaluation
	EvaluationStarts []time.Time
}

// Feedback is the feedback on assistants as personal data: the ratings a
// person gave, and the versions, sets and evaluations of their own
// assistants; this package adapts the feedback's records.
type Feedback interface {
	RatingsOf(ctx context.Context, userID uuid.UUID) ([]AnswerRating, error)
	EraseRatings(ctx context.Context, userID uuid.UUID) error
	// ForgetRatersBefore makes the ratings given before before name
	// nobody, and returns how many.
	ForgetRatersBefore(ctx context.Context, before time.Time) (int, error)
	AssistantFeedbackOf(ctx context.Context, userID uuid.UUID) (AssistantFeedback, error)
	// OwnedAssistants lists the assistants the person owns, read before
	// their account ends and hands them to the organization.
	OwnedAssistants(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// EraseAssistantFeedback removes the sets and evaluations of the
	// assistants named and every version but their current one.
	EraseAssistantFeedback(ctx context.Context, assistantIDs []uuid.UUID) error
	// ExpireEvaluationsBefore deletes the evaluations finished before
	// before and returns how many.
	ExpireEvaluationsBefore(ctx context.Context, before time.Time) (int, error)
	// ExpireEvaluationStarts deletes the starts of evaluations that count
	// for no hourly limit at now and returns how many.
	ExpireEvaluationStarts(ctx context.Context, now time.Time) (int, error)
}

// AIKey is one of a person's own AI keys as the export shows it, never
// its secret; MonthlyLimitUSD is nil for no limit.
type AIKey struct {
	Provider        string
	Last4           string
	MonthlyLimitUSD *float64
	CreatedAt       time.Time
}

// Skill is one of a person's own skills as the export shows it: what its
// SKILL.md declares and says, and its files by path and size.
type Skill struct {
	Name        string
	Description string
	Network     string
	Digest      string
	Approved    bool
	Body        string
	Files       []SkillFile
	CreatedAt   time.Time
}

// SkillProposal is a proposal of a skill in an export.
type SkillProposal struct {
	SkillID   uuid.UUID
	Scope     string
	Name      string
	Reason    string
	Digest    string
	Body      string
	Files     []SkillFile
	CreatedAt time.Time
}

// SkillFile is a file of a skill.
type SkillFile struct {
	Path string
	Size int
}

// Tasks are what assistants do later for people; *tasks.Service is one.
type Tasks interface {
	EraseOf(ctx context.Context, userID uuid.UUID) error
}
