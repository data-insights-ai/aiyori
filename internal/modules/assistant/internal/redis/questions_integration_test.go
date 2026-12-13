// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package redis_test

import (
	"cmp"
	"crypto/rand"
	"errors"
	"os"
	"slices"
	"testing"
	"time"
	"uuid"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"
)

// A question is taken once, its vector waits for the search for its
// time, and a search that waits in vain returns ErrNotFound after its
// wait; the test waits a few milliseconds, never a real timeout.
func TestAQuestionIsTakenOnceAndItsVectorAwaited(t *testing.T) {
	client := goredis.NewClient(&goredis.Options{Addr: cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")})
	t.Cleanup(func() { _ = client.Close() })
	prefix := "test:" + rand.Text() + ":"
	questions := redis.NewQuestions(client, prefix)
	ctx := t.Context()
	id := uuid.NewV7()
	in := embeddings.RelayedQuestion{PersonID: uuid.NewV7(), Text: "when is the release"}
	if err := questions.Ask(ctx, id, in, time.Minute); err != nil {
		t.Fatal(err)
	}
	if ttl := client.TTL(ctx, prefix+"q:"+id.String()).Val(); ttl <= 50*time.Second {
		t.Errorf("question kept for %v", ttl)
	}
	if got, err := questions.Take(ctx, id); err != nil || got != in {
		t.Fatalf("took %+v, %v", got, err)
	}
	if _, err := questions.Take(ctx, id); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("taken twice: %v", err)
	}
	if _, err := questions.Await(ctx, id, 10*time.Millisecond); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a vector before any reply: %v", err)
	}
	out := embeddings.RelayedVector{Vector: []float32{0.5, 1}, Model: embeddings.SearchModel{Provider: "openai", Model: "text-embedding-3-small"}}
	if err := questions.Reply(ctx, id, out, time.Minute); err != nil {
		t.Fatal(err)
	}
	got, err := questions.Await(ctx, id, time.Second)
	if err != nil || !slices.Equal(got.Vector, out.Vector) || got.Model != out.Model {
		t.Errorf("awaited %+v, %v", got, err)
	}
}
