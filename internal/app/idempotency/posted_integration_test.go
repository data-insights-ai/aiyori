// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package idempotency_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
	"uuid"

	kitidem "github.com/bds421/rho-kit/data/v2/idempotency"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// isGone reports whether the answer is the 410 of the message.
func isGone(kept *kitidem.CachedResponse, message uuid.UUID) bool {
	return kept != nil && kept.StatusCode == http.StatusGone && strings.Contains(string(kept.Body), message.String())
}

// lostRequests are requests that end before their answer is kept, as when
// their server is lost: each takes its key's lock and frees it.
type lostRequests struct {
	t     *testing.T
	store *idempotency.Kept
}

func (l lostRequests) attempt(key, body string) (*api.Posting, bool, bool) {
	l.t.Helper()
	ctx := api.WithPosting(l.t.Context())
	token, mismatch, ok, err := l.store.TryLock(ctx, key, []byte(body), time.Minute)
	if err != nil {
		l.t.Fatal(err)
	}
	if ok {
		if err := l.store.Unlock(ctx, key, token); err != nil {
			l.t.Fatal(err)
		}
	}
	return api.PostingOf(ctx), mismatch, ok
}

// A request that posted a message and was lost before its answer was kept
// left the message beside its key, in the post's transaction: once the
// lock is free, its retry gets that message, another body is refused, and
// a message deleted or edited since answers with its 410. A post that
// rolled back left nothing, and one its retry overtook does not commit.
func TestALostRequestLeavesItsMessageBesideItsKey(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := t.Context()
	messages := changed{}
	store := idempotency.NewStore(pool.Pool(), messages.of)
	attempt := lostRequests{t, store}.attempt
	note := func(p *api.Posting, id uuid.UUID, end error) error {
		return pool.InTx(ctx, func(ctx context.Context) error {
			if err := p.Note(ctx, id); err != nil {
				return err
			}
			return end
		})
	}
	boom, message := errors.New("rolled back"), uuid.New()
	first, _, _ := attempt("lost", "a")
	if err := note(first, uuid.New(), boom); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	retry, _, ok := attempt("lost", "a")
	if !ok || retry.Posted() != (uuid.UUID{}) {
		t.Fatalf("after a rollback the key posted %s, %v", retry.Posted(), ok)
	}
	if err := note(retry, message, nil); err != nil {
		t.Fatal(err)
	}
	if err := note(first, uuid.New(), nil); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("the first request, overtaken by its retry: %v", err)
	}
	if again, _, ok := attempt("lost", "a"); !ok || again.Posted() != message {
		t.Errorf("the retry gets %s, %v; want %s", again.Posted(), ok, message)
	}
	if _, mismatch, ok := attempt("lost", "b"); !mismatch || ok {
		t.Errorf("another body: mismatch %v, taken %v", mismatch, ok)
	}
	messages[message] = idempotency.Deleted
	if _, mismatch, ok := attempt("lost", "a"); mismatch || ok {
		t.Errorf("a deleted message: mismatch %v, taken %v", mismatch, ok)
	}
	kept, _, err := store.Get(ctx, "lost", []byte("a"))
	if err != nil || !isGone(kept, message) {
		t.Errorf("the key keeps %+v, %v; want the 410 of the deleted message", kept, err)
	}
}
