// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// forged is a message event as Acme's side would sign it, sent to Beta.
type forged struct {
	ID      uuid.UUID      `json:"id"`
	Type    string         `json:"type"`
	Message map[string]any `json:"message"`
}

// send signs a message event with Acme's secret at Acme's time and hands
// it to Beta; it returns the event's bytes and signature for a replay.
func (s sides) send(t *testing.T, message map[string]any) (event []byte, ts, sig string, err error) {
	t.Helper()
	event, err = json.Marshal(forged{ID: uuid.NewV7(), Type: "message", Message: message})
	if err != nil {
		t.Fatal(err)
	}
	if ts, sig, err = shares.SignShareEvent(t.Context(), s.a.service, s.aShare, event); err != nil {
		t.Fatal(err)
	}
	return event, ts, sig, receive(t.Context(), s.b.service, s.bShare.ID, string(event), ts, sig)
}

// An invitation code no longer connects once its seven days are over.
func TestAnExpiredCodeConnectsNothing(t *testing.T) {
	a, b := newHarnessAt(t, "https://a.example.org", "Acme", nil), newHarnessAt(t, "https://b.example.org", "Beta", nil)
	link(t, a, b)
	link(t, b, a)
	aCtx, _ := a.admin()
	bCtx, _ := b.admin()
	issued, err := a.service.CreateShare(aCtx, a.channel(aCtx, "launch", chat.KindPublic).ID)
	if err != nil {
		t.Fatal(err)
	}
	a.now = a.now.Add(shares.ShareCodeValidity + time.Minute)
	in := shares.AcceptShare{URL: issued.URL, Code: issued.Code}
	if _, err := b.service.AcceptShare(bCtx, b.channel(bCtx, "partner", chat.KindPublic).ID, in); !errors.Is(err, shares.ErrInvalidInput) {
		t.Errorf("an expired code: %v, want ErrInvalidInput", err)
	}
}

// A received text mentions nobody here; an event outside the signature's
// window, a replay of one taken and a change older than the copy do
// nothing.
func TestAStaleReplayedOrOlderEventDoesNothing(t *testing.T) {
	s := shared(t, nil)
	origin, at := uuid.NewV7(), s.a.now
	text := "hi <@" + s.bID.String() + "> <@channel>"
	message := map[string]any{"id": origin, "authorId": uuid.NewV7(), "authorName": "Mallory", "markdown": text, "changedAt": at}
	s.b.now = s.a.now.Add(egress.ReplayWindow + time.Minute)
	if _, _, _, err := s.send(t, message); !errors.Is(err, shares.ErrBadToken) {
		t.Fatalf("a stale timestamp: %v, want ErrBadToken", err)
	}
	s.b.now = s.a.now
	event, ts, sig, err := s.send(t, message)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, origin)
	if err != nil || copied.Markdown != mentions.Escape(text) || !strings.Contains(copied.Markdown, `\<@`) {
		t.Fatalf("copy %q, %v: want its mentions escaped", copied.Markdown, err)
	}
	message["markdown"], message["changedAt"] = "second", at.Add(2*time.Minute)
	if _, _, _, err := s.send(t, message); err != nil {
		t.Fatal(err)
	}
	if err := receive(t.Context(), s.b.service, s.bShare.ID, string(event), ts, sig); err != nil {
		t.Fatalf("a replay: %v", err)
	}
	message["markdown"], message["changedAt"] = "older", at.Add(time.Minute)
	if _, _, _, err := s.send(t, message); err != nil {
		t.Fatal(err)
	}
	if copied, _ = s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, origin); copied.Markdown != "second" {
		t.Errorf("copy %q after a replay and an older edit, want the newest", copied.Markdown)
	}
}

// Only events that verify count against a share's limit, so a forger
// cannot use it up.
func TestTheShareLimitCountsVerifiedEvents(t *testing.T) {
	s := shared(t, &countingLimiter{left: 1})
	for range 3 {
		if err := receive(t.Context(), s.b.service, s.bShare.ID, `{"type":"share.ended"}`, "1", "sha256=00"); !errors.Is(err, shares.ErrBadToken) {
			t.Fatalf("a forged event: %v", err)
		}
	}
	message := map[string]any{"id": uuid.NewV7(), "authorId": uuid.NewV7(), "authorName": "Ann", "markdown": "one", "changedAt": s.a.now}
	if _, _, _, err := s.send(t, message); err != nil {
		t.Fatalf("the first signed event: %v", err)
	}
	message["id"] = uuid.NewV7()
	if _, _, _, err := s.send(t, message); !errors.Is(err, shares.ErrRateLimited) {
		t.Errorf("over the limit: %v, want ErrRateLimited", err)
	}
}

// A reply that names a thread of another channel here as its own goes
// into the shared channel alone, never into that thread.
func TestARelayedReplyStaysInItsChannel(t *testing.T) {
	s := shared(t, nil)
	secret := s.b.channel(s.bCtx, "secret", chat.KindPrivate)
	there := s.b.post(s.bCtx, secret.ID, "private")
	origin := uuid.NewV7()
	message := map[string]any{"id": origin, "authorId": uuid.NewV7(), "authorName": "Mallory", "markdown": "in your thread",
		"threadRootId": there.ID, "threadRootHere": true, "changedAt": s.a.now}
	if _, _, _, err := s.send(t, message); err != nil {
		t.Fatal(err)
	}
	if m, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, origin); err != nil || m.Reply() || m.ChannelID != s.bChan.ID {
		t.Errorf("the reply: %+v, %v; want it alone in the shared channel", m, err)
	}
	if replies := s.b.messages(s.bCtx, secret.ID); len(replies) != 1 || replies[0].Thread.Replies != 0 {
		t.Errorf("#secret %+v", replies)
	}
}

// A reply to a thread that never went across (it is older than the
// share) goes as a message of its own.
func TestAReplyToAnOlderThreadStandsAlone(t *testing.T) {
	s := shared(t, nil)
	now := s.a.now
	s.a.now = now.Add(-time.Hour)
	root := s.a.post(s.aCtx, s.aChan.ID, "before the share")
	s.a.now = now
	reply, err := s.a.chats.Post(s.aCtx, s.aChan.ID, chat.NewMessage{Markdown: "after it", ThreadRootID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, reply.ID)
	copied, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, reply.ID)
	if err != nil || copied.Reply() {
		t.Errorf("copy %+v, %v: want a message of its own", copied, err)
	}
}

// An edit of a message whose copy retention deleted here posts nothing;
// what retention deleted is forgotten once the share ends.
func TestAnEditDoesNotBringBackAnExpiredCopy(t *testing.T) {
	s := shared(t, nil)
	m := s.a.post(s.aCtx, s.aChan.ID, "old news")
	deliver(t, s.a, s.aChan.ID, m.ID)
	s.b.now = s.b.now.Add(48 * time.Hour)
	// The copy, and the line that the other side's account joined.
	if n, err := s.b.records.ExpireMessages(t.Context(), records.Expiry{Before: s.b.now.Add(-24 * time.Hour), Channel: s.bChan.ID}); err != nil || n != 2 {
		t.Fatalf("expired %d, %v", n, err)
	}
	s.a.now = s.b.now
	text := "old news, edited"
	if _, err := s.a.chats.Edit(s.aCtx, m.ID, &text); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, m.ID)
	if _, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, m.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the edit posted the expired copy again: %v", err)
	}
	if expired, err := s.b.chats.OriginExpired(s.bCtx, s.bChan.ID, m.ID); err != nil || !expired {
		t.Fatalf("expired copy not remembered: %t, %v", expired, err)
	}
	if err := s.b.service.DeleteShare(s.bCtx, s.bChan.ID); err != nil {
		t.Fatal(err)
	}
	if expired, err := s.b.chats.OriginExpired(s.bCtx, s.bChan.ID, m.ID); err != nil || expired {
		t.Errorf("the ended share kept what retention deleted: %t, %v", expired, err)
	}
}
