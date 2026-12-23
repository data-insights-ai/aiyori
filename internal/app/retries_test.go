// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	kitidem "github.com/bds421/rho-kit/data/v2/idempotency"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// keyed posts body to path with an Idempotency-Key, as token (an API key)
// or, without one, as a webhook's sender with its token in the header.
func (w contractWorld) keyed(t *testing.T, path, token, hookToken, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if hookToken != "" {
		req.Header.Set("X-Aiyori-Token", hookToken)
	}
	rec := httptest.NewRecorder()
	w.app.handler.ServeHTTP(rec, req)
	return rec
}

// messages are the texts of the channel's messages.
func (w contractWorld) messages(t *testing.T, token string) []string {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/channels/"+w.channel.String()+"/messages", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	w.app.handler.ServeHTTP(rec, req)
	var page api.MessageList
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out []string
	for _, m := range page.Items {
		out = append(out, m.Markdown)
	}
	return out
}

func problemTypeOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var p api.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("not a problem: %d %s", rec.Code, rec.Body)
	}
	return p.Type
}

// A client that lost the answer to its post retries it with the same
// key: the channel gets one message and the client the first answer. The
// key used for another text is refused; another caller's same key is
// theirs.
func TestARetriedPostMakesOneMessage(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	token := w.key(t, identity.ScopeChatWrite, identity.ScopeChatRead)
	path := "/api/v1/channels/" + w.channel.String() + "/messages"

	first := w.keyed(t, path, token, "", "post-1", `{"markdown":"deployed"}`)
	again := w.keyed(t, path, token, "", "post-1", `{"markdown":"deployed"}`)
	if first.Code != http.StatusCreated || again.Code != http.StatusCreated || first.Body.String() != again.Body.String() {
		t.Fatalf("first %d %s, again %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	other := w.keyed(t, path, token, "", "post-1", `{"markdown":"rolled back"}`)
	if other.Code != http.StatusUnprocessableEntity || problemTypeOf(t, other) != api.ProblemIdempotencyReused.URI() {
		t.Errorf("the key for another text: %d %s", other.Code, other.Body)
	}
	another := w.key(t, identity.ScopeChatWrite, identity.ScopeChatRead)
	if rec := w.keyed(t, path, another, "", "post-1", `{"markdown":"deployed"}`); rec.Code != http.StatusCreated || rec.Body.String() == first.Body.String() {
		t.Errorf("another key's post with the same Idempotency-Key: %d %s", rec.Code, rec.Body)
	}
	if got := w.messages(t, token); len(got) != 2 {
		t.Errorf("messages %q, want one per caller", got)
	}
}

// An outside tool's retry through an incoming webhook posts once too; the
// key replays nothing to a request whose token does not verify.
func TestARetriedWebhookPostMakesOneMessage(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	hook := w.app.incomingWebhook(t, w.session, w.channel)
	u, err := url.Parse(hook.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := u.Path
	reader := w.key(t, identity.ScopeChatRead)
	before := len(w.messages(t, reader))
	first := w.keyed(t, path, "", hook.Secret, "build-7", `{"markdown":"build green"}`)
	again := w.keyed(t, path, "", hook.Secret, "build-7", `{"markdown":"build green"}`)
	if first.Code != http.StatusCreated || again.Code != http.StatusCreated || first.Body.String() != again.Body.String() {
		t.Fatalf("first %d %s, again %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	if rec := w.keyed(t, path, "", "omh_wrong", "build-7", `{"markdown":"build green"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("the key with a wrong token: %d %s", rec.Code, rec.Body)
	}
	if got := w.messages(t, reader); len(got) != before+1 {
		t.Errorf("messages %q, want one more than %d", got, before)
	}
}

// created creates a private channel with key, as token.
func (w contractWorld) created(t *testing.T, token, key string) (*httptest.ResponseRecorder, api.Channel) {
	t.Helper()
	rec := w.keyed(t, "/api/v1/channels", token, "", key, `{"name":"standup","kind":"private","topic":"daily"}`)
	var c api.Channel
	if rec.Code == http.StatusCreated {
		if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
	}
	return rec, c
}

// A retried create whose answer holds content keeps only the created id:
// the retry gets what it created, read again as the caller, with the
// first answer's status, and nothing is created twice.
func TestARetriedCreateReadsWhatItCreated(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	token := w.key(t, identity.ScopeChatWrite, identity.ScopeChatRead)
	first, a := w.created(t, token, "create-1")
	again, b := w.created(t, token, "create-1")
	if first.Code != http.StatusCreated || again.Code != http.StatusCreated || a.Id != b.Id || b.Topic != "daily" {
		t.Fatalf("first %d %s, again %d %s", first.Code, first.Body, again.Code, again.Body)
	}
}

// What a key created and the caller may no longer read does not come
// back from the store: its retry is gone, and creates nothing again.
func TestARetryOfWhatIsOutOfReachIsGone(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	token := w.key(t, identity.ScopeChatWrite, identity.ScopeChatRead)
	first, c := w.created(t, token, "create-1")
	if first.Code != http.StatusCreated {
		t.Fatalf("%d %s", first.Code, first.Body)
	}
	caller, err := identity.PrincipalFrom(w.session)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.app.chatStore.DeleteMembers(t.Context(), uuid.UUID(c.Id), []uuid.UUID{caller.UserID}); err != nil {
		t.Fatal(err)
	}
	again, _ := w.created(t, token, "create-1")
	if again.Code != http.StatusGone || problemTypeOf(t, again) != api.ProblemCreatedGone.URI() {
		t.Errorf("the retry after leaving: %d %s", again.Code, again.Body)
	}
}

// A key that may create but not read gets on a retry 403
// created-unreadable with the id the first answer gave, not 410: it was
// created, and the id reveals nothing more.
func TestARetryOfAWriteOnlyKeyGetsTheID(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	token := w.key(t, identity.ScopeChatWrite)
	first, c := w.created(t, token, "create-1")
	again, _ := w.created(t, token, "create-1")
	var p struct {
		Type string    `json:"type"`
		ID   uuid.UUID `json:"id"`
	}
	if first.Code != http.StatusCreated || again.Code != http.StatusForbidden || json.Unmarshal(again.Body.Bytes(), &p) != nil ||
		p.Type != api.ProblemCreatedUnreadable.URI() || p.ID != uuid.UUID(c.Id) {
		t.Fatalf("first %d %s, again %d %s", first.Code, first.Body, again.Code, again.Body)
	}
}

// locks counts the keys whose lock a request takes: taking it records
// who asked (idempotency.Kept.TryLock).
type locks struct {
	kitidem.Store
	taken *atomic.Int32
}

func (l locks) TryLock(ctx context.Context, key string, fingerprint []byte, ttl time.Duration) (string, bool, bool, error) {
	l.taken.Add(1)
	return l.Store.TryLock(ctx, key, fingerprint, ttl)
}

// A vote on an anonymous poll with an Idempotency-Key takes no key's
// lock, so nothing records who asked beside it, not even while it is
// answered; a vote on an open poll does.
func TestAnAnonymousVoteKeepsNoKey(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	token := w.key(t, identity.ScopeChatWrite, identity.ScopeChatRead)
	taken := &atomic.Int32{}
	w.app.kept.Store = locks{Store: w.app.kept.Store, taken: taken}
	for ballot, want := range map[string]int32{"anonymous": 0, "open": 1} {
		posted := w.keyed(t, "/api/v1/channels/"+w.channel.String()+"/messages", token, "", "poll-"+ballot,
			`{"markdown":"Which?","poll":{"options":["A","B"],"ballot":"`+ballot+`"}}`)
		var m api.Message
		err := json.Unmarshal(posted.Body.Bytes(), &m)
		if err != nil || posted.Code != http.StatusCreated {
			t.Fatalf("post the %s poll: %d %s", ballot, posted.Code, posted.Body)
		}
		taken.Store(0)
		voted := w.keyed(t, "/api/v1/messages/"+m.Id.String()+"/interaction/answers", token, "", "vote-"+ballot,
			`{"action":"vote","values":{"choice":{"selected":["1"]}}}`)
		if voted.Code != http.StatusOK || taken.Load() != want {
			t.Errorf("a vote on an %s poll: %d %s, %d locks taken; want %d", ballot, voted.Code, voted.Body, taken.Load(), want)
		}
	}
}

// lossy loses every answer it is to keep, as a server lost between the
// commit and the store does; its lock ends with it.
type lossy struct{ kitidem.Store }

func (s lossy) Set(ctx context.Context, key, token string, _ kitidem.CachedResponse, _ time.Duration) error {
	return s.Unlock(ctx, key, token)
}

// A post whose answer was lost after its commit, with the server, is
// found by its retry: the channel and the webhook's have one message, and
// the retry gets it. The key with another text stays refused.
func TestARetryAfterALostServerFindsItsMessage(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	w.app.kept.Store = lossy{w.app.kept.Store}
	token := w.key(t, identity.ScopeChatWrite, identity.ScopeChatRead)
	hook := w.app.incomingWebhook(t, w.session, w.channel)
	u, err := url.Parse(hook.URL)
	if err != nil {
		t.Fatal(err)
	}
	before := len(w.messages(t, token))
	for path, as := range map[string]struct{ token, hook string }{
		"/api/v1/channels/" + w.channel.String() + "/messages": {token: token},
		u.Path: {hook: hook.Secret},
	} {
		first := w.keyed(t, path, as.token, as.hook, "build-7", `{"markdown":"build green"}`)
		again := w.keyed(t, path, as.token, as.hook, "build-7", `{"markdown":"build green"}`)
		if first.Code != http.StatusCreated || again.Code != http.StatusCreated || first.Body.String() != again.Body.String() {
			t.Errorf("%s: first %d %s, again %d %s", path, first.Code, first.Body, again.Code, again.Body)
		}
		if other := w.keyed(t, path, as.token, as.hook, "build-7", `{"markdown":"build red"}`); other.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: the key for another text: %d %s", path, other.Code, other.Body)
		}
	}
	if got := w.messages(t, token); len(got) != before+2 {
		t.Errorf("messages %q, want two more than %d", got, before)
	}
}
