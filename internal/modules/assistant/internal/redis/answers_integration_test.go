// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package redis_test

import (
	"cmp"
	"crypto/rand"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"
	"uuid"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"
)

// An answer is kept for its time after each write and gone after a
// delete, and an update does not bring it back; Redis's own expiry removes it, so the test reads the TTL
// instead of waiting for it.
func TestACommandAnswerIsKeptOnlyForItsTime(t *testing.T) {
	client := goredis.NewClient(&goredis.Options{Addr: cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")})
	t.Cleanup(func() { _ = client.Close() })
	prefix := "test:" + rand.Text() + ":"
	answers := redis.NewAnswers(client, prefix, 3*time.Minute)
	ctx := t.Context()
	in := assistant.CommandAnswer{
		ID: uuid.NewV7(), AssistantID: uuid.NewV7(), OwnerID: uuid.NewV7(), State: chat.AnswerDone, Problem: chat.ProblemCutOff, Markdown: "**Friday**",
		Request: assistant.CommandRequest{Name: "ask", Arguments: "When?", ThreadRootID: uuid.NewV7(), At: time.Now().UTC().Truncate(time.Second)},
	}
	if err := answers.PutAnswer(ctx, in); err != nil {
		t.Fatal(err)
	}
	if got, err := answers.Answer(ctx, in.ID); err != nil || !reflect.DeepEqual(got, in) {
		t.Fatalf("read %+v, %v", got, err)
	}
	// A revision keeps its ask with the answer until the work role forgets
	// its draft.
	in.Request = assistant.CommandRequest{Name: assistant.DraftCommand, At: in.Request.At, Draft: assistant.DraftAsk{
		Text: "hi all", Preset: assistant.DraftTranslate, Language: "de", Instruction: "short", Context: []assistant.DraftContext{assistant.DraftConversation},
	}}
	if kept, err := answers.UpdateAnswer(ctx, in); err != nil || !kept {
		t.Fatalf("update: %v, %v", kept, err)
	}
	if got, err := answers.Answer(ctx, in.ID); err != nil || !reflect.DeepEqual(got, in) {
		t.Fatalf("read a revision %+v, %v", got, err)
	}
	if ttl := client.TTL(ctx, prefix+in.ID.String()).Val(); ttl <= 2*time.Minute || ttl > 3*time.Minute {
		t.Errorf("kept for %v", ttl)
	}
	if err := answers.DeleteAnswer(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := answers.Answer(ctx, in.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
	if kept, err := answers.UpdateAnswer(ctx, in); err != nil || kept {
		t.Errorf("an update after delete: %v, %v", kept, err)
	}
	if _, err := answers.Answer(ctx, in.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("written again: %v", err)
	}
}
