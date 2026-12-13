// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package feedback is what people think of an assistant's answers and how
// its owner compares its versions (docs/explanation/assistants.md,
// "Feedback"): a person rates an answer they read, the owner sees the
// answers, failures, cost and ratings of each version without the
// raters' names, and compares two versions on saved example questions
// (an evaluation set) before switching. Ratings are their rater's
// personal data (RatingRecords).
package feedback

import (
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Reason is why an answer did not help.
type Reason string

// The reasons a person may give.
const (
	ReasonWrong      Reason = "wrong"
	ReasonIncomplete Reason = "incomplete"
	ReasonUnclear    Reason = "unclear"
	ReasonOffTopic   Reason = "offTopic"
	ReasonOther      Reason = "other"
)

// Reasons are every reason, in the order the API lists them.
var Reasons = []Reason{ReasonWrong, ReasonIncomplete, ReasonUnclear, ReasonOffTopic, ReasonOther}

// Rating is one person's opinion of one answer. AnswerID is the answer's
// run: the reply in chat, or a slash command's private answer.
type Rating struct {
	ID          uuid.UUID
	AnswerID    uuid.UUID
	AssistantID uuid.UUID
	// RaterID is who rated; zero once retention forgot it.
	RaterID uuid.UUID
	// Version is the assistant's version that answered; 0 for an answer
	// recorded before versions were.
	Version int
	Helpful bool
	// Reason is empty for a helpful answer, and may be for another.
	Reason  Reason
	RatedAt time.Time
}

// NewRating is what a person says of an answer.
type NewRating struct {
	Helpful bool
	Reason  Reason
}

// RatedRun is an answer's run as rating needs it.
type RatedRun struct {
	ID          uuid.UUID
	AssistantID uuid.UUID
	ChannelID   uuid.UUID
	RequestedBy uuid.UUID
	Version     int
	Trigger     runs.Trigger
	State       chat.AnswerState
}

// VersionResult is how one version of an assistant did: what it was, how
// many answers it wrote and how many failed, what they cost and how
// people rated them, by reason, without names.
type VersionResult struct {
	Version      int
	Provider     string
	Model        string
	Instructions string
	Browser      bool
	Workspace    bool
	Web          bool
	CreatedAt    time.Time
	// Current says it is the version that answers now.
	Current   bool
	Answers   int
	Failed    int
	CostUSD   float64
	Helpful   int
	Unhelpful int
	Reasons   map[Reason]int
}

// EvaluationSet is an assistant's saved example questions.
type EvaluationSet struct {
	ID          uuid.UUID
	AssistantID uuid.UUID
	Name        string
	Questions   []string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SavedVersion is one saved version of an assistant's settings, as its
// owner's export holds it.
type SavedVersion struct {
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

// NewEvaluationSet is what a set is saved with.
type NewEvaluationSet struct {
	Name      string
	Questions []string
}

// Side is one of the two versions an evaluation compares, as it was when
// the evaluation started: a saved version, or a candidate (Version 0)
// not saved yet.
type Side struct {
	Version  int
	Settings Version
}

// SideChoice names a side to compare: a saved version, or a candidate.
type SideChoice struct {
	// Version is a saved version; 0 for Candidate.
	Version   int
	Candidate *Version
}

// NewEvaluation is what an evaluation starts with: the set whose
// questions both sides answer.
type NewEvaluation struct {
	SetID uuid.UUID
	Sides [2]SideChoice
}

// State is how far an evaluation is.
type State string

// The states of an evaluation.
const (
	StateRunning State = "running"
	StateDone    State = "done"
	// StateFailed: its job gave up; the answers so far stay.
	StateFailed State = "failed"
)

// Answer is one side's answer to one question of an evaluation.
type Answer struct {
	Question     int
	Side         int
	Text         string
	State        chat.AnswerState
	Problem      chat.AnswerProblem
	InputTokens  int
	OutputTokens int
	CostUSD      float64
}

// Evaluation compares two versions of an assistant on the questions of a
// set, as they were when it started.
type Evaluation struct {
	ID          uuid.UUID
	AssistantID uuid.UUID
	// SetID is zero once the set was deleted.
	SetID     uuid.UUID
	SetName   string
	Questions []string
	Sides     [2]Side
	State     State
	// StartedBy is who starts it, for the hourly limit (LimitWindow). It
	// is stored apart as a start, which deleting the evaluation keeps, and
	// a read leaves it zero.
	StartedBy  uuid.UUID
	CreatedAt  time.Time
	FinishedAt *time.Time
	// Answers are those written so far; a list leaves them out.
	Answers []Answer
}

// Cost is what each side's answers cost so far.
func (e Evaluation) Cost() [2]float64 {
	var out [2]float64
	for _, a := range e.Answers {
		out[a.Side] += a.CostUSD
	}
	return out
}

// Page is a page of a list and the cursor of the next, empty at the end.
type Page[T any] struct {
	Items []T
	Next  string
}
