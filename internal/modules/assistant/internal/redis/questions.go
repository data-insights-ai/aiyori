// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package redis

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
)

// QuestionPrefix is where the api leaves the questions of the workspace
// search for the work role and waits for their vectors; tests pass their
// own. The work role's Redis user reaches only these keys of it.
const QuestionPrefix = "assistant:search:"

// Questions implements assistant.QueryRelay: a question is one value the
// work role takes (GETDEL), its vector one list the api pops with a
// timeout (BLPOP), both expiring after ttl, so a question's text stays in
// Redis no longer than its search waits.
type Questions struct {
	client goredis.Cmdable
	prefix string
}

// NewQuestions returns the relay on client under prefix.
func NewQuestions(client goredis.Cmdable, prefix string) *Questions {
	return &Questions{client: client, prefix: prefix}
}

func (q *Questions) questionKey(id uuid.UUID) string { return q.prefix + "q:" + id.String() }
func (q *Questions) vectorKey(id uuid.UUID) string   { return q.prefix + "v:" + id.String() }

// Ask implements assistant.QueryRelay.
func (q *Questions) Ask(ctx context.Context, id uuid.UUID, question embeddings.RelayedQuestion, ttl time.Duration) error {
	value, err := json.Marshal(question)
	if err != nil {
		return fmt.Errorf("encode the question: %w", err)
	}
	return q.client.Set(ctx, q.questionKey(id), value, ttl).Err()
}

// Take implements assistant.QueryRelay.
func (q *Questions) Take(ctx context.Context, id uuid.UUID) (embeddings.RelayedQuestion, error) {
	raw, err := q.client.GetDel(ctx, q.questionKey(id)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return embeddings.RelayedQuestion{}, assistant.ErrNotFound
	}
	if err != nil {
		return embeddings.RelayedQuestion{}, err
	}
	var out embeddings.RelayedQuestion
	if err := json.Unmarshal(raw, &out); err != nil {
		return embeddings.RelayedQuestion{}, fmt.Errorf("decode the question: %w", err)
	}
	return out, nil
}

// Reply implements assistant.QueryRelay.
func (q *Questions) Reply(ctx context.Context, id uuid.UUID, v embeddings.RelayedVector, ttl time.Duration) error {
	value, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode the vector: %w", err)
	}
	key := q.vectorKey(id)
	if err := q.client.RPush(ctx, key, value).Err(); err != nil {
		return err
	}
	return q.client.PExpire(ctx, key, ttl).Err()
}

// Await implements assistant.QueryRelay.
func (q *Questions) Await(ctx context.Context, id uuid.UUID, wait time.Duration) (embeddings.RelayedVector, error) {
	got, err := q.client.BLPop(ctx, wait, q.vectorKey(id)).Result()
	if errors.Is(err, goredis.Nil) {
		return embeddings.RelayedVector{}, assistant.ErrNotFound
	}
	if err != nil {
		return embeddings.RelayedVector{}, err
	}
	var out embeddings.RelayedVector
	if err := json.Unmarshal([]byte(got[1]), &out); err != nil {
		return embeddings.RelayedVector{}, fmt.Errorf("decode the vector: %w", err)
	}
	return out, nil
}
