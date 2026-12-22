// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
)

// fromBeta is Acme's copy of a message written at Beta.
func (s sides) fromBeta(t *testing.T, text string) chat.MessageView {
	t.Helper()
	m := s.b.post(s.bCtx, s.bChan.ID, text)
	deliver(t, s.b, s.bChan.ID, m.ID)
	copied, err := s.a.chats.MessageByOrigin(s.aCtx, s.aChan.ID, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	return copied
}

// reply is Acme's reply in the thread of rootID, sent across.
func (s sides) reply(t *testing.T, rootID uuid.UUID) chat.MessageView {
	t.Helper()
	r, err := s.a.chats.Post(s.aCtx, s.aChan.ID, chat.NewMessage{Markdown: "a reply", ThreadRootID: rootID})
	if err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, r.ID)
	return r
}

// A channel shared with Beta and later with Corp: a reply in a thread
// Beta began goes to Corp as a message of its own, not into a thread
// Corp never had.
func TestAReplyInAFormerPartnersThreadStandsAlone(t *testing.T) {
	s := shared(t, nil)
	root := s.fromBeta(t, "from Beta")
	if err := s.a.service.DeleteShare(s.aCtx, s.aChan.ID); err != nil {
		t.Fatal(err)
	}
	c := newHarnessAt(t, "https://c.example.org", "Corp", nil)
	link(t, s.a, c)
	link(t, c, s.a)
	cCtx, _ := c.admin()
	corp := c.channel(cCtx, "corp", chat.KindPublic)
	issued, err := s.a.service.CreateShare(s.aCtx, s.aChan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.service.AcceptShare(cCtx, corp.ID, shares.AcceptShare{URL: issued.URL, Code: issued.Code}); err != nil {
		t.Fatal(err)
	}
	r := s.reply(t, root.ID)
	copied, err := c.chats.MessageByOrigin(cCtx, corp.ID, r.ID)
	if err != nil || copied.Reply() {
		t.Errorf("the reply at Corp: %+v, %v; want a message of its own", copied, err)
	}
	if ev := s.a.lastEvent(t); ev.Message.ThreadRootID != (uuid.UUID{}) {
		t.Errorf("Corp was told of the thread %s it never had", ev.Message.ThreadRootID)
	}
}

// A reply in a thread whose first message retention deleted at the side
// that wrote it arrives there as a message of its own.
func TestAReplyToAnExpiredThreadStandsAlone(t *testing.T) {
	s := shared(t, nil)
	root := s.fromBeta(t, "from Beta")
	s.b.now = s.b.now.Add(48 * time.Hour)
	s.a.now = s.b.now
	if _, err := s.b.records.ExpireMessages(t.Context(), records.Expiry{Before: s.b.now.Add(-24 * time.Hour), Channel: s.bChan.ID}); err != nil {
		t.Fatal(err)
	}
	r := s.reply(t, root.ID)
	copied, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, r.ID)
	if err != nil || copied.Reply() {
		t.Errorf("the reply at Beta: %+v, %v; want a message of its own", copied, err)
	}
}
