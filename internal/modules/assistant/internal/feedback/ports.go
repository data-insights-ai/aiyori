// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Store keeps the ratings, versions, sets and evaluations;
// internal/modules/assistant/internal/postgres implements it. A lookup that finds nothing
// returns assistant.ErrNotFound. A change writes its events in its
// transaction.
type Store interface {
	RatedRun(ctx context.Context, answerID uuid.UUID) (RatedRun, error)
	// SaveRating stores r, replacing the rater's rating of the answer.
	SaveRating(ctx context.Context, r Rating, evs []assistant.Event) error
	// DeleteRating removes the rater's rating of the answer; ErrNotFound
	// for none.
	DeleteRating(ctx context.Context, answerID, raterID uuid.UUID, evs []assistant.Event) error
	// RatingsOf lists the rater's ratings of the answers named.
	RatingsOf(ctx context.Context, raterID uuid.UUID, answerIDs []uuid.UUID) ([]Rating, error)
	// VersionResults lists the assistant's versions below before, newest
	// first, with what each did.
	VersionResults(ctx context.Context, assistantID uuid.UUID, before, limit int) ([]VersionResult, error)
	Version(ctx context.Context, assistantID uuid.UUID, version int) (Version, error)

	EvaluationSets(ctx context.Context, assistantID uuid.UUID) ([]EvaluationSet, error)
	EvaluationSet(ctx context.Context, id uuid.UUID) (EvaluationSet, error)
	CountEvaluationSets(ctx context.Context, assistantID uuid.UUID) (int, error)
	InsertEvaluationSet(ctx context.Context, s EvaluationSet, ev assistant.Event) error
	UpdateAgentEvaluationSet(ctx context.Context, s EvaluationSet, ev assistant.Event) error
	DeleteAgentEvaluationSet(ctx context.Context, id uuid.UUID, ev assistant.Event) error

	// InsertEvaluation stores e with its sides, running, and a start of
	// e.StartedBy that DeleteAgentEvaluation does not remove; ErrConflict while
	// another evaluation of the assistant runs, ErrRateLimited when
	// e.StartedBy has perHour starts in the LimitWindow before e.CreatedAt.
	InsertEvaluation(ctx context.Context, e Evaluation, perHour int, ev assistant.Event) error
	// Evaluations lists the assistant's evaluations older than the cursor
	// id, newest first, with their sides and without answers.
	Evaluations(ctx context.Context, assistantID, before uuid.UUID, limit int) ([]Evaluation, error)
	EvaluationStore
	DeleteAgentEvaluation(ctx context.Context, id uuid.UUID, ev assistant.Event) error
}

// EvaluationStore is what the work role needs to answer an evaluation.
type EvaluationStore interface {
	// Evaluation returns one evaluation with its sides and answers.
	Evaluation(ctx context.Context, id uuid.UUID) (Evaluation, error)
	// SaveAnswer stores one side's answer to one question, recorded by the
	// run runID; an answer stored before stays.
	SaveAnswer(ctx context.Context, evaluationID uuid.UUID, a Answer, runID uuid.UUID, ev assistant.Event) error
	// FinishEvaluation closes a running evaluation as state.
	FinishEvaluation(ctx context.Context, id uuid.UUID, state State, at time.Time, ev assistant.Event) error
}

// Instructions reads the organization's instructions, which an evaluation
// answers with as every run does; the assistant module's store answers it.
type Instructions interface {
	OrganizationInstructions(ctx context.Context) (string, error)
}

// Assistants loads an assistant the caller may change (ErrNotFound or
// ErrForbidden otherwise); the assistant service answers it.
type Assistants interface {
	Managed(ctx context.Context, id uuid.UUID) (assistant.Assistant, error)
}

// Messages reads an answer in chat as the caller, which tells whether
// they may read it; the chat service answers it.
type Messages interface {
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
}

// People names whom a change of an assistant's feedback goes to: its
// owner, or the admins for the organization's. The identity service
// answers it, without checking a caller.
type People interface {
	AssistantAccount(ctx context.Context, id uuid.UUID) (identity.User, error)
	AdminIDs(ctx context.Context) ([]uuid.UUID, error)
}

// Queue hands a started evaluation to the work role
// (internal/modules/assistant/internal/feedback/jobs).
type Queue interface {
	EnqueueEvaluation(ctx context.Context, id uuid.UUID) error
}

// OpenRuns lists the evaluation runs still writing that started before
// a time; internal/modules/assistant/internal/postgres implements it.
type OpenRuns interface {
	OpenEvaluationRuns(ctx context.Context, before time.Time) ([]uuid.UUID, error)
}
