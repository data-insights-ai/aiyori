// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal_test

import (
	"context"
	"iter"
	"log/slog"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/personal"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// fake answers every port of the part. It records the erasure's
// calls; Fail, when set, is returned by the step it names.
type fake struct {
	mu    sync.Mutex
	Fail  map[string]error
	Calls []string
	// What the part reads for the export.
	Keys       []personal.AIKey
	Skills     []personal.Skill
	Proposals  []personal.SkillProposal
	Rules      []personal.AIRule
	EventRules []personal.AIEventRule
	Asked      []runs.Confirmation
	Summaries  []summaries.Summary
	Files      []workfiles.ExportedFile
	Ratings    []personal.AnswerRating
	Assistants personal.AssistantFeedback
	Owned      []uuid.UUID
	// HeldRuns is how many runs Forget says a hold keeps.
	HeldRuns int
	// ForgotErased says the sweep forgot the runs of erased accounts,
	// ErasedRuns how many it says it forgot.
	ForgotErased bool
	ErasedRuns   int
	// Log is the part's log; nil for slog.Default.
	Log *slog.Logger
	// What the sweep and the erasure were given.
	ForgotBefore, RatersForgotBefore, EvaluationsExpiredBefore, StartsExpiredAt time.Time
	SummariesExpired, FilesExpired                                              []records.Expiry
	ErasedAssistants, VisitorRuleChannels                                       []uuid.UUID
}

func (m *fake) call(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Calls = append(m.Calls, name)
	return m.Fail[name]
}

// part is the assistants' part on m.
func (m *fake) part(now func() time.Time) module.Personal {
	return personal.Part(personal.Ports{
		Runs: m, Feedback: m, AIKeys: m, AIRules: m, Skills: m, Summaries: m, Tasks: m, Workspaces: m, RunRetention: 3650 * 24 * time.Hour, Now: now, Log: m.Log,
	})
}

func none[T any]() iter.Seq2[T, error] { return func(func(T, error) bool) {} }

func (m *fake) RunsBy(context.Context, uuid.UUID) iter.Seq2[runs.Run, error] {
	return none[runs.Run]()
}
func (m *fake) Forget(context.Context, uuid.UUID) (int, error) { return m.HeldRuns, m.call("runs") }
func (m *fake) ForgetBefore(_ context.Context, before time.Time) (int, error) {
	m.ForgotBefore = before
	return 0, nil
}
func (m *fake) ForgetErased(context.Context) (int, error) {
	m.ForgotErased = true
	return m.ErasedRuns, nil
}
func (m *fake) PersonalKeys(context.Context, uuid.UUID) ([]personal.AIKey, error) { return m.Keys, nil }
func (m *fake) ErasePerson(context.Context, uuid.UUID) error                      { return m.call("ai keys") }
func (m *fake) RulesOf(context.Context, uuid.UUID) ([]personal.AIRule, []runs.Confirmation, error) {
	return m.Rules, m.Asked, nil
}
func (m *fake) EventRulesOf(context.Context, uuid.UUID) ([]personal.AIEventRule, error) {
	return m.EventRules, nil
}
func (m *fake) EraseVisitorRules(_ context.Context, _ uuid.UUID, channels []uuid.UUID) error {
	m.VisitorRuleChannels = append(m.VisitorRuleChannels, channels...)
	return m.call("visitor rules")
}
func (m *fake) EraseRules(context.Context, uuid.UUID) error { return m.call("ai rules") }
func (m *fake) PersonalSkills(context.Context, uuid.UUID) ([]personal.Skill, error) {
	return m.Skills, nil
}
func (m *fake) EraseSkillsOf(context.Context, uuid.UUID) error { return m.call("skills") }
func (m *fake) PersonalProposals(context.Context, uuid.UUID) ([]personal.SkillProposal, error) {
	return m.Proposals, nil
}
func (m *fake) EraseProposalsOf(context.Context, uuid.UUID) error { return m.call("skill proposals") }
func (m *fake) EraseOf(context.Context, uuid.UUID) error          { return m.call("tasks") }
func (m *fake) PersonSummaries(context.Context, uuid.UUID, uuid.UUID) ([]summaries.Summary, error) {
	return m.Summaries, nil
}
func (m *fake) DeletePersonSummaries(context.Context, uuid.UUID, uuid.UUID) (int, error) {
	return 0, m.call("summaries")
}
func (m *fake) ExpireSummaries(_ context.Context, e records.Expiry) (int, error) {
	m.SummariesExpired = append(m.SummariesExpired, e)
	return 0, nil
}
func (m *fake) FilesOf(context.Context, uuid.UUID) ([]workfiles.ExportedFile, error) {
	return m.Files, nil
}
func (m *fake) EraseFilesOf(context.Context, uuid.UUID) error { return m.call("workspace files") }
func (m *fake) ExpireFiles(_ context.Context, e records.Expiry) (int, error) {
	m.FilesExpired = append(m.FilesExpired, e)
	return 0, nil
}
func (m *fake) RatingsOf(context.Context, uuid.UUID) ([]personal.AnswerRating, error) {
	return m.Ratings, nil
}
func (m *fake) EraseRatings(context.Context, uuid.UUID) error { return m.call("ratings") }
func (m *fake) ForgetRatersBefore(_ context.Context, before time.Time) (int, error) {
	m.RatersForgotBefore = before
	return 0, nil
}
func (m *fake) AssistantFeedbackOf(context.Context, uuid.UUID) (personal.AssistantFeedback, error) {
	return m.Assistants, nil
}
func (m *fake) OwnedAssistants(context.Context, uuid.UUID) ([]uuid.UUID, error) { return m.Owned, nil }
func (m *fake) EraseAssistantFeedback(_ context.Context, assistantIDs []uuid.UUID) error {
	if err := m.call("assistants' evaluations"); err != nil {
		return err
	}
	m.ErasedAssistants = append(m.ErasedAssistants, assistantIDs...)
	return nil
}
func (m *fake) ExpireEvaluationsBefore(_ context.Context, before time.Time) (int, error) {
	m.EvaluationsExpiredBefore = before
	return 0, nil
}
func (m *fake) ExpireEvaluationStarts(_ context.Context, now time.Time) (int, error) {
	m.StartsExpiredAt = now
	return 0, nil
}
