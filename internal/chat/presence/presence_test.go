// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/presence/presencetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// seen maps each of ids to the presence the caller sees of them; one it
// may not see has none.
func (h *harness) seen(ctx context.Context, ids ...uuid.UUID) map[uuid.UUID]presence.PresenceState {
	h.T.Helper()
	list, err := h.service.ListPresence(ctx, ids)
	if err != nil {
		h.T.Fatal(err)
	}
	out := map[uuid.UUID]presence.PresenceState{}
	for _, v := range list {
		out[v.UserID] = v.Presence
	}
	return out
}

// flush sends the states that changed.
func (h *harness) flush() {
	h.T.Helper()
	if err := h.service.FlushStates(h.T.Context()); err != nil {
		h.T.Fatal(err)
	}
}

// flushed flushes and returns whose states were sent since the last
// call, in the order they went out.
func (h *harness) flushed() []uuid.UUID {
	h.T.Helper()
	h.flush()
	return h.told()
}

// told returns whose states were sent since the last call.
func (h *harness) told() []uuid.UUID {
	var out []uuid.UUID
	for _, b := range h.states.batches {
		for _, st := range b {
			out = append(out, st.UserID)
		}
	}
	h.states.batches = nil
	return out
}

func TestPresenceIsOnlineAwayOfflineAndShownOnlyToCoMembers(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	_, bobID := h.Member()
	carla, _ := h.Member()
	if _, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID}); err != nil {
		t.Fatal(err)
	}

	conn := presence.Connection{UserID: bobID, ID: "tab-1"}
	h.connected(conn)
	if got := h.flushed(); !slices.Equal(got, []uuid.UUID{bobID}) {
		t.Errorf("told %v, want bob's state, once", got)
	}
	if seen := h.seen(ada, adaID, bobID); seen[bobID] != presence.Online || seen[adaID] != presence.Offline {
		t.Errorf("ada sees %v", seen)
	}
	if seen := h.seen(carla, bobID); seen[bobID] != "" {
		t.Errorf("carla, who shares nothing with bob, sees him %s", seen[bobID])
	}

	// Five minutes without activity: the sweep makes bob away.
	h.Now = h.Now.Add(5 * time.Minute)
	h.keep(conn)
	if got := h.flushed(); !slices.Equal(got, []uuid.UUID{bobID}) {
		t.Errorf("going away told %v", got)
	}
	if seen := h.seen(ada, bobID); seen[bobID] != presence.Away {
		t.Errorf("idle bob is %s", seen[bobID])
	}
	h.disconnected(conn)
	if got := h.flushed(); !slices.Equal(got, []uuid.UUID{bobID}) {
		t.Errorf("leaving told %v", got)
	}
	if seen := h.seen(ada, bobID); seen[bobID] != presence.Offline {
		t.Errorf("after leaving bob is %s", seen[bobID])
	}
	if got := h.flushed(); len(got) != 0 {
		t.Errorf("nothing changed, yet a flush told %v", got)
	}
}

func TestManyChangesOfOnePersonWithinASecondAreOneState(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	_, bobID := h.Member()
	// Bob reconnects 5,000 times in ten seconds; the api flushes every second.
	conn := presence.Connection{UserID: bobID, ID: "flap"}
	flushes := 0
	for i := range 5000 {
		h.connected(conn)
		h.disconnected(conn)
		h.Now = h.Now.Add(2 * time.Millisecond)
		if i%500 == 499 {
			h.flush()
			flushes++
		}
	}
	if got := h.told(); len(got) != flushes {
		t.Errorf("5,000 reconnects sent %d states in %d flushes, want one each", len(got), flushes)
	}

	// Ada's activity ends after she left: she was offline already.
	tab := presence.Connection{UserID: adaID, ID: "tab"}
	h.connected(tab)
	h.disconnected(tab)
	h.flush()
	h.told()
	h.Now = h.Now.Add(5 * time.Minute)
	h.keep()
	if got := h.flushed(); len(got) != 0 {
		t.Errorf("an offline person going idle told %v", got)
	}
	if seen := h.seen(ada, adaID); seen[adaID] != presence.Offline {
		t.Errorf("ada is %s", seen[adaID])
	}
}

func TestAFloodOfChangesIsSentInBatchesFirstComeFirst(t *testing.T) {
	h := newHarness(t)
	const people = 1001 // a full batch and one more
	var first uuid.UUID
	for i := range people {
		_, id := h.Member()
		if i == 0 {
			first = id
		}
		h.connected(presence.Connection{UserID: id, ID: "tab"})
	}
	batch := h.flushed()
	if len(batch) != 1000 || batch[0] != first {
		t.Fatalf("the first flush sent %d states, first %v; want 1,000, the first to change first", len(batch), batch[:1])
	}
	if rest := h.flushed(); len(rest) != 1 {
		t.Errorf("the second flush sent %d", len(rest))
	}
}

func TestAFailedBroadcastIsSentWithTheNextFlush(t *testing.T) {
	h := newHarness(t)
	_, adaID := h.Member()
	h.connected(presence.Connection{UserID: adaID, ID: "tab"})
	h.states.fail = errors.New("redis is gone")
	if err := h.service.FlushStates(t.Context()); err == nil {
		t.Fatal("a failed broadcast returned no error")
	}
	if got := h.flushed(); !slices.Equal(got, []uuid.UUID{adaID}) {
		t.Errorf("the next flush told %v", got)
	}
}

func TestAConnectionThatIsNotRenewedEnds(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	if err := h.service.Connected(t.Context(), presence.Connection{UserID: adaID, ID: "lost"}); err != nil {
		t.Fatal(err)
	}
	h.flushed()
	// The replica that held it is gone: nobody renews it.
	h.Now = h.Now.Add(presence.DefaultConnectionTTL)
	if err := h.service.KeepPresence(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if got := h.flushed(); !slices.Equal(got, []uuid.UUID{adaID}) {
		t.Errorf("told %v", got)
	}
	if seen := h.seen(ada, adaID); seen[adaID] != presence.Offline {
		t.Errorf("ada is %s", seen[adaID])
	}
}

// connected, disconnected and keep tell the service what the node and the
// renewal would.
func (h *harness) connected(c presence.Connection) {
	h.T.Helper()
	if err := h.service.Connected(h.T.Context(), c); err != nil {
		h.T.Fatal(err)
	}
}

func (h *harness) disconnected(c presence.Connection) {
	h.T.Helper()
	if err := h.service.Disconnected(h.T.Context(), c); err != nil {
		h.T.Fatal(err)
	}
}

func (h *harness) keep(conns ...presence.Connection) {
	h.T.Helper()
	if err := h.service.KeepPresence(h.T.Context(), conns); err != nil {
		h.T.Fatal(err)
	}
}

// active reports input in a tab in front, hidden a tab going to the
// background.
func (h *harness) active(ctx context.Context) { h.report(ctx, true) }

func (h *harness) hidden(ctx context.Context) { h.report(ctx, false) }

func (h *harness) report(ctx context.Context, focused bool) {
	h.T.Helper()
	if err := h.service.ReportActivity(ctx, focused); err != nil {
		h.T.Fatal(err)
	}
}

// attending tells whether Attending names the person.
func (h *harness) attending(id uuid.UUID) bool {
	h.T.Helper()
	got, err := h.service.Attending(h.T.Context(), []uuid.UUID{id})
	if err != nil {
		h.T.Fatal(err)
	}
	return slices.Equal(got, []uuid.UUID{id})
}

func TestAttendingIsATabInFrontUsedWithinTwoMinutes(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	conn := presence.Connection{UserID: adaID, ID: "tab"}

	// No connection: input alone attends nobody.
	h.active(ada)
	if h.attending(adaID) {
		t.Error("attending without a connection")
	}
	// A tab connects in the background: connected, online, not attending.
	h.connected(conn)
	h.hidden(ada)
	if h.attending(adaID) {
		t.Error("a tab in the background attends")
	}
	// Input in front attends for two minutes, and no longer.
	h.active(ada)
	if !h.attending(adaID) {
		t.Error("input in front does not attend")
	}
	// The api renews the connection well within its minute.
	h.Now = h.Now.Add(time.Minute)
	h.keep(conn)
	h.Now = h.Now.Add(time.Minute - time.Second)
	h.keep(conn)
	if !h.attending(adaID) {
		t.Error("attending ended within two minutes")
	}
	h.Now = h.Now.Add(time.Second)
	h.keep(conn)
	if h.attending(adaID) {
		t.Error("a tab in front of an empty desk attends")
	}
	if seen := h.seen(ada, adaID); seen[adaID] != presence.Online {
		t.Errorf("ada is %s: not attending is still online for five minutes", seen[adaID])
	}
	// Going to the background ends attending at once and leaves presence.
	h.active(ada)
	h.hidden(ada)
	if h.attending(adaID) {
		t.Error("attending after the tab went to the background")
	}
	if seen := h.seen(ada, adaID); seen[adaID] != presence.Online {
		t.Errorf("going to the background changed presence: %s", seen[adaID])
	}
	// Away (five minutes without input) attends nobody either.
	for range 5 {
		h.Now = h.Now.Add(time.Minute)
		h.keep(conn)
	}
	if seen := h.seen(ada, adaID); seen[adaID] != presence.Away || h.attending(adaID) {
		t.Errorf("away ada is %s, attending %t", seen[adaID], h.attending(adaID))
	}
	// Input attends again; losing the connection ends it.
	h.active(ada)
	h.disconnected(conn)
	if h.attending(adaID) {
		t.Error("attending without a connection")
	}
}

func TestTypingGoesToTheChannelAtMostOncePerInterval(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	root := h.Post(ada, c.ID, "root")
	h.Store.Events()

	if err := h.service.Typing(ada, c.ID, root.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Typing(ada, c.ID, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	got := h.Live.Events()
	if len(got) != 1 || got[0].Type != chat.TypingStarted || got[0].Topic != chat.ChannelTopic(c.ID) ||
		got[0].UserID != adaID || got[0].ThreadRootID != root.ID {
		t.Fatalf("published %+v, want one typing.started in the thread", got)
	}
	if stored := h.Store.Events(); len(stored) != 0 {
		t.Errorf("typing went into the outbox: %v", stored)
	}
	h.Now = h.Now.Add(3 * time.Second)
	if err := h.service.Typing(ada, c.ID, uuid.UUID{}); err != nil || len(h.Live.Events()) != 1 {
		t.Errorf("after the interval: %v", err)
	}

	if err := h.service.Typing(bob, c.ID, uuid.UUID{}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a reader who is no member typed: %v", err)
	}
	reply := h.Reply(ada, root, "reply", false)
	if err := h.service.Typing(ada, c.ID, reply.ID); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("typing in a reply's thread: %v", err)
	}
}

func TestAPostNamesItsAuthorSoTypingStops(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Store.Events()
	h.Post(ada, c.ID, "done")
	// The post's own event, and the statistics' hint.
	events := h.Store.Events()
	if len(events) != 2 || events[0].UserID != adaID {
		t.Fatalf("events %+v", events)
	}
}

func TestAssistantsHaveNoPresenceAndOnlineAnswersHere(t *testing.T) {
	ada, bob, bot := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	accounts := assistants.AssistantAccounts{Accounts: chattest.Accounts{ada: true, bob: true, bot: true}, Assistants: map[uuid.UUID]bool{bot: true}}
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	store := chattest.NewStore()
	chats := chat.NewService(store, accounts, membackend.New(), chat.WithClock(clock))
	rooms := channels.New(chats, store)
	service := presence.New(chats, store, presence.WithLive(presencetest.NewLive(clock), &presencetest.Publisher{}))
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	c, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "with-bot", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{bob, bot} {
		if _, err := rooms.AddMember(as(ada), c.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Connected(t.Context(), presence.Connection{UserID: bob, ID: "tab"}); err != nil {
		t.Fatal(err)
	}

	list, err := service.ListPresence(as(ada), []uuid.UUID{ada, bob, bot})
	if err != nil || len(list) != 3 ||
		slices.ContainsFunc(list, func(v presence.View) bool { return (v.UserID == bot) != (v.Presence == "") }) {
		t.Errorf("ada sees %+v, %v: the people's presence, none for the assistant", list, err)
	}
	online, known, err := service.Online(t.Context(), []uuid.UUID{ada, bob, bot})
	if err != nil || !known || !slices.Equal(online, []uuid.UUID{bob}) {
		t.Errorf("online %v, known %t, %v; want bob only", online, known, err)
	}
	if err := service.ReportActivity(as(bob), true); err != nil {
		t.Fatal(err)
	}
	if attending, err := service.Attending(t.Context(), []uuid.UUID{ada, bob}); err != nil || !slices.Equal(attending, []uuid.UUID{bob}) {
		t.Errorf("attending %v, %v; want bob", attending, err)
	}
	now = now.Add(5 * time.Minute)
	if online, _, err := service.Online(t.Context(), []uuid.UUID{bob}); err != nil || len(online) != 0 {
		t.Errorf("away bob is online: %v, %v", online, err)
	}

	untrackedStore := chattest.NewStore()
	untracked := presence.New(chat.NewService(untrackedStore, accounts, membackend.New()), untrackedStore)
	if online, known, err := untracked.Online(t.Context(), []uuid.UUID{bob}); err != nil || known || online != nil {
		t.Errorf("without presence: %v, %t, %v", online, known, err)
	}
	if attending, err := untracked.Attending(t.Context(), []uuid.UUID{bob}); err != nil || attending != nil {
		t.Errorf("attending without presence: %v, %v", attending, err)
	}
}

func TestAKeyReportsNoActivity(t *testing.T) {
	h := newHarness(t)
	_, adaID := h.Member()
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, Role: identity.RoleMember, KeyID: uuid.NewV7()})
	if err := h.service.ReportActivity(key, true); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a key reported activity: %v", err)
	}
}
