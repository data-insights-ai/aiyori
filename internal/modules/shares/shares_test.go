// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// link makes from's outside calls reach to's service as its HTTP
// adapter would: the connection with a code, and signed events.
func link(t *testing.T, from, to *harness) {
	from.sender.Answer = func(r egress.Request) (egress.Response, error) {
		ctx := context.WithoutCancel(t.Context())
		var err error
		var body []byte
		switch {
		case strings.HasSuffix(r.URL, "/api/v1/channel-shares/connect"):
			var c shares.ShareConnect
			if err = json.Unmarshal(r.Body, &c); err == nil {
				var out shares.ShareConnected
				if out, err = connect(ctx, to.service, c); err == nil {
					body, err = json.Marshal(out)
				}
			}
		case strings.HasSuffix(r.URL, "/api/v1/channel-shares/events"):
			var env struct {
				ShareID uuid.UUID `json:"shareId"`
				Event   string    `json:"event"`
			}
			if err = json.Unmarshal(r.Body, &env); err == nil {
				err = receive(ctx, to.service, env.ShareID, env.Event, r.Headers[egress.HeaderTimestamp], r.Headers[egress.HeaderSignature])
				body = to.answers
			}
		}
		switch {
		case errors.Is(err, shares.ErrBadToken):
			return egress.Response{Status: 401}, nil
		case errors.Is(err, shares.ErrConflict):
			return egress.Response{Status: 409}, nil
		case err != nil:
			return egress.Response{Status: 500}, nil
		case body != nil:
			return egress.Response{Status: 200, Body: body}, nil
		}
		return egress.Response{Status: 204}, nil
	}
}

// sides are two workspaces whose channels #launch (Acme) and #partner
// (Beta) are shared, each with its admin and their share.
type sides struct {
	a, b           *harness
	aCtx, bCtx     context.Context
	aID, bID       uuid.UUID
	aChan, bChan   chat.ChannelView
	aShare, bShare shares.Share
}

// shared links the two; bLimiter, when set, bounds what Beta receives.
func shared(t *testing.T, bLimiter shares.Limiter) sides {
	s := sides{a: newHarnessAt(t, "https://a.example.org", "Acme", nil), b: newHarnessAt(t, "https://b.example.org", "Beta", bLimiter)}
	link(t, s.a, s.b)
	link(t, s.b, s.a)
	s.aCtx, s.aID = s.a.admin()
	s.bCtx, s.bID = s.b.admin()
	s.a.people[s.aID], s.b.people[s.bID] = "Alice", "Bea"
	s.aChan = s.a.channel(s.aCtx, "launch", chat.KindPublic)
	s.bChan = s.b.channel(s.bCtx, "partner", chat.KindPrivate)
	member, _ := s.a.member()
	if _, err := s.a.service.CreateShare(member, s.aChan.ID); !errors.Is(err, shares.ErrForbidden) {
		t.Fatalf("a member shared: %v", err)
	}
	issued, err := s.a.service.CreateShare(s.aCtx, s.aChan.ID)
	if err != nil || issued.URL != "https://a.example.org" || !strings.HasPrefix(issued.Code, shares.ShareCodePrefix) {
		t.Fatalf("%+v, %v", issued, err)
	}
	s.bShare, err = s.b.service.AcceptShare(s.bCtx, s.bChan.ID, shares.AcceptShare{URL: issued.URL, Code: issued.Code})
	if err != nil || s.bShare.PeerName != "Acme" || s.bShare.State != shares.ShareActive {
		t.Fatalf("%+v, %v", s.bShare, err)
	}
	if s.aShare, _, err = s.a.service.ChannelShare(s.aCtx, s.aChan.ID); err != nil || s.aShare.PeerName != "Beta" || s.aShare.PeerShareID != s.bShare.ID {
		t.Fatalf("%+v, %v", s.aShare, err)
	}
	return s
}

// deliver hands h's change of a message to its relay and sends what is due.
func deliver(t *testing.T, h *harness, channelID, messageID uuid.UUID) {
	t.Helper()
	if err := h.service.MessageChanged(t.Context(), channelID, messageID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// An admin's code connects two channels once; the other side's account,
// named after its workspace, joins each channel; the connecting side
// keeps the secret sealed (Ports.Sealer), bound to its share; a used code
// connects nothing more.
func TestTwoWorkspacesShareAChannel(t *testing.T) {
	s := shared(t, nil)
	if stored, err := s.b.store.ShareByID(t.Context(), s.bShare.ID); err != nil || stored.SecretSalt != nil ||
		len(stored.SealedSecret) == 0 || strings.Contains(string(stored.SealedSecret), "omsec_") {
		t.Errorf("the connecting side keeps %q, %v", stored.SealedSecret, err)
	}
	members, err := s.a.chats.Members(s.aCtx, s.aChan.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("members of #launch %+v, %v", members, err)
	}
	other, _ := s.b.admin()
	again := s.b.channel(other, "again", chat.KindPublic)
	_, err = s.b.service.AcceptShare(other, again.ID, shares.AcceptShare{URL: "https://a.example.org", Code: shares.ShareCodePrefix + strings.Repeat("A", 64)})
	if !errors.Is(err, shares.ErrInvalidInput) {
		t.Errorf("a wrong code: %v", err)
	}
	if _, err := s.a.service.CreateShare(s.aCtx, s.aChan.ID); !errors.Is(err, shares.ErrConflict) {
		t.Errorf("shared twice: %v", err)
	}
	if err := receive(t.Context(), s.b.service, s.bShare.ID, `{"type":"share.ended"}`, "1", "sha256=00"); !errors.Is(err, shares.ErrBadToken) {
		t.Errorf("a forged event: %v", err)
	}
}

// Messages, replies, edits and deletions go across with names in place of
// mentions; copies never come back; a removed author's name goes; ending
// the share on one side ends it on the other.
func TestMessagesGoAcrossASharedChannel(t *testing.T) {
	s := shared(t, nil)
	m, err := s.a.chats.Post(s.aCtx, s.aChan.ID, chat.NewMessage{Markdown: "hi <@" + s.aID.String() + "> <@channel>"})
	if err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, m.ID)
	copied, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, m.ID)
	if err != nil || copied.AuthorID != s.bShare.AccountID || copied.Origin.AuthorName != "Alice" || copied.Markdown != "hi @Alice @channel" {
		t.Fatalf("copy %+v, %v", copied, err)
	}
	reply, err := s.b.chats.Post(s.bCtx, s.bChan.ID, chat.NewMessage{Markdown: "hello back", ThreadRootID: copied.ID})
	if err != nil {
		t.Fatal(err)
	}
	deliver(t, s.b, s.bChan.ID, reply.ID)
	back, err := s.a.chats.MessageByOrigin(s.aCtx, s.aChan.ID, reply.ID)
	if err != nil || back.ThreadRootID != m.ID || back.Origin.AuthorName != "Bea" {
		t.Fatalf("reply on A %+v, %v", back, err)
	}
	if err := s.a.service.MessageChanged(t.Context(), s.aChan.ID, back.ID); err != nil || len(s.a.store.ShareDeliveries()) != 1 {
		t.Errorf("a copy went back: %v, %d deliveries", err, len(s.a.store.ShareDeliveries()))
	}
	text := "hi all"
	s.a.now = s.a.now.Add(time.Minute) // an edit is newer than the post
	s.b.now = s.a.now
	if _, err := s.a.chats.Edit(s.aCtx, m.ID, &text); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, m.ID)
	if copied, _ = s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, m.ID); copied.Markdown != "hi all" {
		t.Errorf("edit not relayed: %q", copied.Markdown)
	}
	if err := s.a.chats.Delete(s.aCtx, m.ID); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, m.ID)
	if copied, _ = s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, m.ID); !copied.Deleted() {
		t.Error("deletion not relayed")
	}
	if err := s.b.service.AuthorRemoved(t.Context(), s.bID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.b.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if back, _ = s.a.chats.MessageByOrigin(s.aCtx, s.aChan.ID, reply.ID); back.Origin.AuthorName != "" {
		t.Errorf("a removed author's name stayed: %q", back.Origin.AuthorName)
	}
	if err := s.b.service.DeleteShare(s.bCtx, s.bChan.ID); err != nil {
		t.Fatal(err)
	}
	if _, shared, err := s.a.service.ChannelShare(s.aCtx, s.aChan.ID); err != nil || shared {
		t.Errorf("A still shares: %v %v", shared, err)
	}
}

// A reply whose thread has not arrived waits: the other side answers 409
// and the delivery is tried again.
func TestAReplyWaitsForItsThread(t *testing.T) {
	s := shared(t, nil)
	root, _ := s.a.chats.Post(s.aCtx, s.aChan.ID, chat.NewMessage{Markdown: "root"})
	reply, _ := s.a.chats.Post(s.aCtx, s.aChan.ID, chat.NewMessage{Markdown: "reply", ThreadRootID: root.ID})
	deliver(t, s.a, s.aChan.ID, reply.ID)
	if d := s.a.store.ShareDeliveries(); len(d) != 1 || d[0].Status != egress.DeliveryPending || d[0].StatusCode != 409 {
		t.Fatalf("%+v", d)
	}
	deliver(t, s.a, s.aChan.ID, root.ID)
	s.a.now = s.a.now.Add(egress.DefaultRetryPolicy.MaxDelay)
	s.b.now = s.a.now
	if _, err := s.a.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, reply.ID); err != nil {
		t.Errorf("the reply did not follow its thread: %v", err)
	}
}

// A finished delivery to the other side tells the channel's browsers, as
// a webhook's does: the share's view counts what did not go across.
func TestAShareDeliveryTellsItsChannel(t *testing.T) {
	s := shared(t, nil)
	m, err := s.a.chats.Post(s.aCtx, s.aChan.ID, chat.NewMessage{Markdown: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	before := len(s.a.store.Events())
	deliver(t, s.a, s.aChan.ID, m.ID)
	told := slices.Contains(s.a.store.Events()[before:], s.aChan.ID)
	if !told {
		t.Errorf("events %+v, want share.changed on the channel", s.a.store.Events()[before:])
	}
}

// A demo instance shares no channel and joins none.
func TestDemoModeSharesNoChannel(t *testing.T) {
	h := newHarnessAt(t, "https://a.example.org", "Acme", nil)
	demo := shares.NewService(shares.Ports{Store: h.store, Chat: h.chats, Demo: true})
	admin, _ := h.admin()
	c := h.channel(admin, "ops", chat.KindPublic)
	if _, err := demo.CreateShare(admin, c.ID); !errors.Is(err, shares.ErrForbidden) {
		t.Errorf("sharing a channel in demo mode = %v, want ErrForbidden", err)
	}
	join := shares.AcceptShare{URL: "https://chat.partner.example", Code: "omshare_abc"}
	if _, err := demo.AcceptShare(admin, c.ID, join); !errors.Is(err, shares.ErrForbidden) {
		t.Errorf("joining a shared channel in demo mode = %v, want ErrForbidden", err)
	}
}

// The module hears every change of a message and of an answer, and an
// event without a message is an error its job retries.
func TestTheModuleHearsEveryChangeOfAMessage(t *testing.T) {
	s := shared(t, nil)
	hears := s.a.service.Hears()
	for _, e := range []chat.EventType{chat.MessagePosted, chat.MessageEdited, chat.MessageDeleted, chat.AnswerUpdated} {
		if hears[module.CoreEvent(e)] == nil {
			t.Errorf("%s is not heard", e)
		}
	}
	m := s.a.post(s.aCtx, s.aChan.ID, "heard")
	payload, _ := json.Marshal(map[string]string{"channelId": s.aChan.ID.String(), "messageId": m.ID.String()})
	if err := hears[module.CoreEvent(chat.MessagePosted)](t.Context(), payload); err != nil || len(s.a.store.ShareDeliveries()) == 0 {
		t.Errorf("heard: %v, %d deliveries", err, len(s.a.store.ShareDeliveries()))
	}
	if err := hears[module.CoreEvent(chat.MessageEdited)](t.Context(), []byte(`{}`)); err == nil {
		t.Error("an event without a message")
	}
}
