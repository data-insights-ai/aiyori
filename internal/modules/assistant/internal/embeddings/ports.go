// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package embeddings

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// SearchModel is the organization's embedding model for the workspace
// search; the zero value is the search turned off, which finds by words
// alone.
type SearchModel struct {
	Provider string
	Model    string
}

// On reports whether a model is set.
func (m SearchModel) On() bool { return m.Provider != "" && m.Model != "" }

// Ref is how chat names the model of a vector: "provider/model".
func (m SearchModel) Ref() string { return m.Provider + "/" + m.Model }

// SearchSettings tells the organization's embedding model; the billing
// service answers it, without a caller.
type SearchSettings interface {
	CurrentSearchModel(ctx context.Context) (SearchModel, error)
}

// EmbedCall is texts to embed with a model, paid with the secret of the
// key billing chose.
type EmbedCall struct {
	Provider string
	Model    string
	Secret   runs.Secret
	Inputs   []string
}

// Embedder turns texts into vectors, one per input in order, and says
// what the call used (clients/llm).
type Embedder interface {
	Embed(ctx context.Context, c EmbedCall) ([][]float32, runs.Usage, error)
}

// Index is what the work role embeds through chat: the queue, the texts
// through the body reader (ADR 0006) and the vectors; *chat.Service
// answers it. None of it checks a caller.
type Index interface {
	QueuedEmbeddings(ctx context.Context, skip []search.Pair, limit int) ([]search.Queued, error)
	DropQueued(ctx context.Context, queued []search.Queued) error
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
	SaveEmbeddings(ctx context.Context, es []search.Embedding, current string) error
}

// The problems of a question to the workspace search besides billing's:
// no model is set, the person searched too often this hour, or the
// call failed. The search then finds by words alone.
const (
	ProblemSearchOff chat.AnswerProblem = "off"
)

// DefaultEmbedBatch is how many queued messages Index embeds at most in
// one pass, unless the configuration says otherwise.
const DefaultEmbedBatch = 500

// Question is a question to embed: its text, who asked, and the run it
// is part of, which pays as it is billed (Bill); a person's own search
// through the API has no assistant or channel and counts against
// SearchesPerHour.
type Question struct {
	Text        string
	PersonID    uuid.UUID
	AssistantID uuid.UUID
	ChannelID   uuid.UUID
	Direct      bool
	Trigger     runs.Trigger
	// Hourly says the question counts against SearchesPerHour.
	Hourly bool
}

// RelayedQuestion is a person's question on its way to the work role,
// which embeds it.
type RelayedQuestion struct {
	PersonID uuid.UUID `json:"personId"`
	Text     string    `json:"text"`
}

// RelayedVector is the work role's answer: the question's vector and its
// model, or the problem why there is none.
type RelayedVector struct {
	Vector  []float32          `json:"vector,omitempty"`
	Model   SearchModel        `json:"model"`
	Problem chat.AnswerProblem `json:"problem,omitempty"`
}

// QueryRelay carries a question from serve, which holds no provider key
// (docs/adr/0013-egress.md), to the work role and its vector back;
// internal/redis answers it. Nothing of it is kept longer than
// ttl, and Take removes the question.
type QueryRelay interface {
	Ask(ctx context.Context, id uuid.UUID, q RelayedQuestion, ttl time.Duration) error
	// Take returns and removes a question; ErrNotFound once it is gone.
	Take(ctx context.Context, id uuid.UUID) (RelayedQuestion, error)
	Reply(ctx context.Context, id uuid.UUID, v RelayedVector, ttl time.Duration) error
	// Await waits for the reply at most wait; ErrNotFound when none came.
	Await(ctx context.Context, id uuid.UUID, wait time.Duration) (RelayedVector, error)
}

// QuestionQueue enqueues the job that embeds a relayed question in the
// work role (workspace/jobs).
type QuestionQueue interface {
	EnqueueQuestion(ctx context.Context, id uuid.UUID) error
}

// DefaultSearchWait is how long a search waits for its question's vector
// unless configured otherwise (AI_SEARCH_WAIT); then it finds by words.
const DefaultSearchWait = 10 * time.Second
