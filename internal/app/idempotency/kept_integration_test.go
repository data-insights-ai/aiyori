// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package idempotency_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
	"uuid"

	kitidem "github.com/bds421/rho-kit/data/v2/idempotency"

	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// sent is a message a request posts: by person, to channel.
type sent struct{ message, person, channel uuid.UUID }

// posting answers 201 with the message it posted, as postMessage does.
func posting(s sent, calls *int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"` + s.message.String() + `","channelId":"` + s.channel.String() + `","text":"secret plans"}`))
	})
}

// changed is what became of the messages so far, as chat tells it.
type changed map[uuid.UUID]idempotency.Change

func (c changed) of(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]idempotency.Change, error) {
	out := map[uuid.UUID]idempotency.Change{}
	for _, id := range ids {
		out[id] = c[id]
	}
	return out, nil
}

// asKey calls next as one of person's API keys.
func asKey(person uuid.UUID, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := identity.Principal{UserID: person, KeyID: uuid.New()}
		next.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
	})
}

// step runs f, when the case has one.
func step(f func(sent) error, s sent) error {
	if f == nil {
		return nil
	}
	return f(s)
}

// A kept answer holds the message's text as it was posted. Once the
// message is deleted or retention removed it, its retry gets the 410
// message-deleted; once it is edited, the 410 message-edited. Both name
// the message and hold no text, and the retry posts nothing again: whether
// the change came after the answer was kept (on its outbox event) or
// before (the store finds it as it keeps it). An edit after the deletion
// leaves message-deleted; retention checks only its channel's answers.
// Erasing the person who posted it through one of their keys deletes the
// kept answer, also once a change replaced it.
func TestKeptAnswersGoWithTheirMessageAndPerson(t *testing.T) {
	pool, _ := testdb.New(t)
	messages := changed{}
	store := idempotency.NewStore(pool.Pool(), messages.of)
	keep := idempotency.Middleware(store, ada, slog.New(slog.DiscardHandler))
	forget := func(s sent) error {
		messages[s.message] = idempotency.Deleted
		return store.Forget(t.Context(), s.message)
	}
	edit := func(s sent) error {
		messages[s.message] = idempotency.Edited
		return store.Edited(t.Context(), s.message)
	}
	expire := func(s sent) error {
		messages[s.message] = idempotency.Deleted
		return store.Expired(t.Context(), s.channel)
	}
	erase := func(s sent) error {
		return store.Personal().Erase(t.Context(), module.Erasure{Person: s.person})
	}
	edited, gone := answer{http.StatusGone, "#message-edited"}, answer{http.StatusGone, "#message-deleted"}
	for name, c := range map[string]struct {
		before, after func(sent) error
		retries       int
		want          answer
	}{
		"deleted-later": {after: forget, retries: 1, want: gone},
		"deleted-first": {before: func(s sent) error { messages[s.message] = idempotency.Deleted; return nil }, retries: 1, want: gone},
		"expired-later": {after: expire, retries: 1, want: gone},
		"expired-elsewhere": {
			after:   func(s sent) error { return expire(sent{message: s.message, channel: uuid.New()}) },
			retries: 1, want: posted,
		},
		"edited-later":        {after: edit, retries: 1, want: edited},
		"edited-first":        {before: func(s sent) error { messages[s.message] = idempotency.Edited; return nil }, retries: 1, want: edited},
		"edited-then-expired": {after: func(s sent) error { return errors.Join(edit(s), expire(s)) }, retries: 1, want: gone},
		"deleted-then-edited": {after: func(s sent) error { return errors.Join(forget(s), edit(s)) }, retries: 1, want: gone},
		"person-erased":       {after: erase, retries: 2, want: posted},
		"edited-then-erased":  {after: func(s sent) error { return errors.Join(edit(s), erase(s)) }, retries: 2, want: posted},
	} {
		s, calls := sent{message: uuid.New(), person: uuid.New(), channel: uuid.New()}, 0
		h := asKey(s.person, idempotency.About("id", keep(posting(s, &calls))))
		if err := step(c.before, s); err != nil {
			t.Fatal(err)
		}
		first := post(t, h, name, "{}")
		if err := step(c.after, s); err != nil {
			t.Fatal(err)
		}
		again := post(t, h, name, "{}")
		body := again.Body.String()
		text, named := strings.Contains(body, posted.holds), strings.Contains(body, `"messageId":"`+s.message.String()+`"`)
		if calls != c.retries || again.Code != c.want.status || !strings.Contains(body, c.want.holds) || text != (c.want == posted) ||
			named == (c.want == posted) {
			t.Errorf("%s: %d calls, first %d, retry %d %s", name, calls, first.Code, again.Code, body)
		}
	}
}

// answer is what a retry gets: its status and what its body holds.
type answer struct {
	status int
	holds  string
}

var posted = answer{http.StatusCreated, "secret plans"}

// Erasing a person while their request is answered leaves nothing: its
// answer, kept after the erasure, finds no row of theirs to add to and
// is not kept.
func TestAnErasureWhileAnsweredKeepsNothing(t *testing.T) {
	pool, _ := testdb.New(t)
	store := idempotency.NewStore(pool.Pool(), nil)
	person := uuid.New()
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: person, KeyID: uuid.New()})
	token, _, ok, err := store.TryLock(ctx, "in-flight", []byte("fp"), time.Minute)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := store.Personal().Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(ctx, "in-flight", token, kitidem.CachedResponse{StatusCode: http.StatusOK, Body: []byte(`{}`)}, time.Hour); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := pool.Pool().QueryRow(t.Context(), `SELECT count(*) FROM idempotency.kept_messages WHERE person = $1`, person).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if kept, _, err := store.Get(ctx, "in-flight", []byte("fp")); rows != 0 || kept != nil || err != nil {
		t.Errorf("after the erasure: %d rows of the person, kept %v, %v", rows, kept, err)
	}
}
