// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
)

// fixture names a message or an author of testdata/events-v0.1.json.
func fixture(suffix string) uuid.UUID {
	return uuid.MustParse("0195f0a0-0000-7000-8000-00000000" + suffix)
}

// sendRaw signs event with Acme's secret and hands its exact bytes to Beta.
func (s sides) sendRaw(t *testing.T, event []byte) error {
	t.Helper()
	ts, sig, err := shares.SignShareEvent(t.Context(), s.a.service, s.aShare, event)
	if err != nil {
		t.Fatal(err)
	}
	return receive(t.Context(), s.b.service, s.bShare.ID, string(event), ts, sig)
}

// What a workspace of the previous minor sends still applies here: its
// frozen events, replayed in order, post, thread (in a thread of either
// side), edit and delete the copies, clear a removed author and end the
// share (docs/adr/0033-api-compatibility-and-versions.md).
func TestEventsOfThePreviousMinorStillApply(t *testing.T) {
	raw, err := os.ReadFile("testdata/events-v0.1.json")
	if err != nil {
		t.Fatal(err)
	}
	var frozen struct {
		Events []struct {
			Name  string         `json:"name"`
			Event jsontext.Value `json:"event"`
		} `json:"events"`
	}
	if err := json.Unmarshal(raw, &frozen); err != nil || len(frozen.Events) == 0 {
		t.Fatalf("%d events, %v", len(frozen.Events), err)
	}
	s := shared(t, nil)
	here, err := s.b.chats.Post(s.bCtx, s.bChan.ID, chat.NewMessage{ID: fixture("00ff"), Markdown: "Shall we?"})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range frozen.Events {
		if err := s.sendRaw(t, e.Event); err != nil {
			t.Fatalf("%s: %v", e.Name, err)
		}
	}
	root, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, fixture("a001"))
	if err != nil || root.Markdown != "Launch on Tuesday?" || root.Origin.AuthorName != "" {
		t.Errorf("the first message %+v, %v: want it edited, its removed author cleared", root, err)
	}
	reply, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, fixture("a002"))
	if err != nil || !reply.Deleted() || reply.ThreadRootID != root.ID {
		t.Errorf("the reply %+v, %v: want it deleted in the first message's thread", reply, err)
	}
	answer, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, fixture("a004"))
	if err != nil || answer.ThreadRootID != here.ID {
		t.Errorf("the reply to Beta's message %+v, %v: want it in that thread", answer, err)
	}
	if _, ok, err := s.b.service.ChannelShare(s.bCtx, s.bChan.ID); err != nil || ok {
		t.Errorf("still shared: %t, %v", ok, err)
	}
}

// Members and event types this side does not know are taken and
// ignored, without an error that would make the sender give up; an event
// of a newer protocol version is ErrConflict (409), which its sender
// retries, and nothing of it is applied.
func TestUnknownMembersAreTakenAndANewerVersionWaits(t *testing.T) {
	s := shared(t, nil)
	message := `"message":{"id":"0195f0a0-0000-7000-8000-00000000a003","authorId":"0195f0a0-0000-7000-8000-00000000b003",` +
		`"authorName":"Cleo","markdown":"from the future","format":"rich","changedAt":"2026-11-27T09:00:00.5Z"}`
	for name, event := range map[string]string{
		"more members": `{"id":"` + uuid.NewV7().String() + `","protocolVersion":1,"type":"message","priority":"high",` + message + `}`,
		"a new type":   `{"id":"` + uuid.NewV7().String() + `","protocolVersion":1,"type":"reaction.added","reaction":"+1"}`,
	} {
		if err := s.sendRaw(t, []byte(event)); err != nil {
			t.Errorf("%s: %v, want it taken", name, err)
		}
	}
	copied, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, fixture("a003"))
	if err != nil || copied.Markdown != "from the future" {
		t.Errorf("copy %+v, %v", copied, err)
	}
	newer := `{"id":"` + uuid.NewV7().String() + `","protocolVersion":2,"type":"message",` +
		`"message":{"id":"0195f0a0-0000-7000-8000-00000000a005","authorId":"0195f0a0-0000-7000-8000-00000000b003",` +
		`"authorName":"Cleo","markdown":"later","changedAt":"2026-11-27T09:00:00.5Z"}}`
	if err := s.sendRaw(t, []byte(newer)); !errors.Is(err, shares.ErrConflict) {
		t.Errorf("a newer version: %v, want ErrConflict", err)
	}
	if _, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, fixture("a005")); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the newer event was applied: %v", err)
	}
}

// Each side stores the version the other named when connecting: the
// answer's, and the request's when it names one; the connect request
// names none while it is 1, so an inviting side of v0.1, which refuses
// members it does not know, takes it. Every event names the version
// both sides speak.
func TestConnectingStoresTheOtherSidesVersion(t *testing.T) {
	s := shared(t, nil)
	var request map[string]any
	if err := json.Unmarshal(s.b.sender.Requests()[0].Body, &request); err != nil || request["protocolVersion"] != nil || request["code"] == nil {
		t.Errorf("connect: %v, %v; want no protocolVersion", request, err)
	}
	if s.bShare.PeerProtocolVersion != 1 || s.aShare.PeerProtocolVersion != 0 {
		t.Errorf("stored versions: Beta %d, Acme %d; want the answer's 1 and none", s.bShare.PeerProtocolVersion, s.aShare.PeerProtocolVersion)
	}
	issued, err := s.a.service.CreateShare(s.aCtx, s.a.channel(s.aCtx, "next", chat.KindPublic).ID)
	if err != nil {
		t.Fatal(err)
	}
	in := shares.ShareConnect{Code: issued.Code, URL: "https://c.example.org", ShareID: uuid.NewV7(), Name: "Cosmo", ProtocolVersion: 2}
	if _, err := connect(t.Context(), s.a.service, in); err != nil {
		t.Fatal(err)
	}
	if stored, err := s.a.store.ShareByID(t.Context(), issued.ID); err != nil || stored.PeerProtocolVersion != 2 {
		t.Errorf("a request naming 2: stored %d, %v", stored.PeerProtocolVersion, err)
	}
	m := s.a.post(s.aCtx, s.aChan.ID, "hello")
	deliver(t, s.a, s.aChan.ID, m.ID)
	if version := lastEventVersion(t, s.a); version != 1 {
		t.Errorf("event version %d, want 1", version)
	}
}

// An event type newer than the other side's stored version waits, shown
// to the share's managers, instead of going out or being dropped, and
// its content is not read. The sender learns the other side's update
// from its answer to another event (v0.1's 204 without a body means 1),
// which makes what waited due at once, in the newer version.
func TestAnEventTooNewForThePeerWaitsForItsUpdate(t *testing.T) {
	s, m := waitingMessage(t)
	waiting := func(want int) {
		t.Helper()
		sh, _, err := s.a.service.ChannelShare(s.aCtx, s.aChan.ID)
		if err != nil || sh.WaitingDeliveries != want || sh.FailedDeliveries != 0 {
			t.Errorf("waiting %d, failed %d, %v; want %d waiting", sh.WaitingDeliveries, sh.FailedDeliveries, err, want)
		}
	}
	waiting(1)
	for _, answer := range []string{"", `{"protocolVersion":1}`, `{"protocolVersion":2}`} {
		s.b.answers = []byte(answer)
		removeAuthor(t, s.a)
	}
	if stored, err := s.a.store.ShareByID(t.Context(), s.aShare.ID); err != nil || stored.PeerProtocolVersion != 2 {
		t.Fatalf("the stored version after the answers: %d, %v; want 2", stored.PeerProtocolVersion, err)
	}
	if _, err := s.a.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, m.ID); err != nil {
		t.Errorf("not copied at once after the update: %v", err)
	}
	if version := lastEventVersion(t, s.a); version != 2 {
		t.Errorf("sent in version %d, want 2", version)
	}
	waiting(0)
}

// Waiting uses up no retries: after more hours of waiting than a
// delivery has tries, a failure that passes once the other side has
// updated is still retried.
func TestWaitingUsesUpNoRetries(t *testing.T) {
	s, m := waitingMessage(t)
	for range 6 {
		s.a.now = s.a.now.Add(time.Hour)
		if _, err := s.a.service.DeliverDue(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	s.b.now, s.b.answers = s.a.now, []byte(`{"protocolVersion":2}`)
	link := s.a.sender.Answer
	failOnce := false
	s.a.sender.Answer = func(r egress.Request) (egress.Response, error) {
		if !strings.Contains(string(r.Body), `\"type\":\"message\"`) || failOnce {
			return link(r)
		}
		failOnce = true
		return egress.Response{Status: 503}, nil
	}
	removeAuthor(t, s.a)
	if _, err := s.a.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !failOnce {
		t.Fatal("the message was not tried once the other side updated")
	}
	s.a.now = s.a.now.Add(2 * time.Hour)
	s.b.now = s.a.now
	if _, err := s.a.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, m.ID); err != nil {
		t.Errorf("not retried after the failure: %v", err)
	}
}

// waitingMessage is a share whose sides both speak version 2, but Acme
// stored Beta's 1, with a message of a type version 2 brought: it waits.
func waitingMessage(t *testing.T) (sides, chat.MessageView) {
	t.Helper()
	s := shared(t, nil)
	shares.Speak(t, 2)
	shares.RaiseEventVersion(t, "message", 2)
	before := len(s.a.sender.Requests())
	m := s.a.post(s.aCtx, s.aChan.ID, "for newer peers only")
	deliver(t, s.a, s.aChan.ID, m.ID)
	if sent := len(s.a.sender.Requests()); sent != before {
		t.Fatalf("%d requests sent to a peer of version 1", sent-before)
	}
	return s, m
}

// removeAuthor has h tell the other side that an author was removed, an
// event every version knows, and sends it.
func removeAuthor(t *testing.T, h *harness) {
	t.Helper()
	if err := h.service.AuthorRemoved(t.Context(), uuid.NewV7()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// lastEventVersion is the protocolVersion of the last event h sent.
func lastEventVersion(t *testing.T, h *harness) int {
	t.Helper()
	sent := h.sender.Requests()
	var envelope struct {
		Event string `json:"event"`
	}
	if err := json.Unmarshal(sent[len(sent)-1].Body, &envelope); err != nil {
		t.Fatal(err)
	}
	var event struct {
		ProtocolVersion int `json:"protocolVersion"`
	}
	if err := json.Unmarshal([]byte(envelope.Event), &event); err != nil {
		t.Fatal(err)
	}
	return event.ProtocolVersion
}
