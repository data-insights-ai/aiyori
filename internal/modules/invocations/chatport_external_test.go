// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// external is a world with one service account of owner (Nobody for the
// organization's) whose webhook sends to agent.example, opted in when
// optedIn, and the asker's mention of it in a conversation of kind that
// the asker and members are in.
func external(t *testing.T, owner uuid.UUID, optedIn bool, kind chat.Kind, members ...uuid.UUID) (*world, chat.Invoke) {
	t.Helper()
	in := asking(channelOf(kind))
	in.AgentKind = identity.KindService
	in.Members = append([]uuid.UUID{in.AskerID}, members...)
	w := &world{
		agents:   invocationstest.Agents{in.AgentID: {Account: invocations.Account{Kind: identity.KindService}, Owner: owner}},
		webhooks: invocationstest.Webhooks{Hosts: map[uuid.UUID]string{in.AgentID: "agent.example"}},
	}
	return w, in
}

// opted opens the port in w, with the workspace's switch on and, when
// optedIn, the owner's opt-in to the envelope of this version.
func opted(t *testing.T, w *world, in chat.Invoke, optedIn bool) (invocations.Chat, *invocationstest.Store) {
	t.Helper()
	port, store := portingIn(w, invocations.Caps{})
	store.SetMentionWithoutMembership(true)
	if optedIn {
		e := invocations.Envelope{AgentID: in.AgentID, Version: invocations.EnvelopeVersion, OptedInBy: uuid.NewV7(), OptedInAt: time.Now()}
		err := store.OptIn(t.Context(), e)
		if err != nil {
			t.Fatal(err)
		}
	}
	return port, store
}

// A service account is external only with its webhook and its owner's
// opt-in, and then reads the message and is logged with its host;
// without either, as an integration's or a workflow's account, it is
// none: not asked and not logged.
func TestTheChatPortDerivesAnExternalAgent(t *testing.T) {
	w, in := external(t, invocations.Nobody, true, chat.KindPrivate)
	port, store := opted(t, w, in, true)
	got, err := port.Invoke(t.Context(), in)
	if err != nil || !got.Admitted() || got.Invocation.Grant.Reach != chat.ReachMessage {
		t.Fatalf("opted in: %+v, %v", got, err)
	}
	logged := store.Invocations()
	if len(logged) != 1 || logged[0].Runtime != invocations.RuntimeExternal || logged[0].Host != "agent.example" {
		t.Errorf("logged %+v", logged)
	}
	for name, change := range map[string]func(w *world, in chat.Invoke) bool{
		"without the opt-in":  func(*world, chat.Invoke) bool { return false },
		"without its webhook": func(w *world, in chat.Invoke) bool { delete(w.webhooks.Hosts, in.AgentID); return true },
		"an integration's":    func(w *world, in chat.Invoke) bool { w.webhooks.Integrations = []uuid.UUID{in.AgentID}; return true },
		"a workflow's account": func(w *world, in chat.Invoke) bool {
			a := w.agents[in.AgentID]
			a.Keyless = true
			w.agents[in.AgentID] = a
			return true
		},
	} {
		w, in := external(t, invocations.Nobody, true, chat.KindPrivate)
		port, store := opted(t, w, in, change(w, in))
		got, err := port.Invoke(t.Context(), in)
		if err != nil || !got.NotAsked || len(store.Invocations()) != 0 {
			t.Errorf("%s: %+v, %v, logged %+v", name, got, err, store.Invocations())
		}
	}
}

// In a public channel, which the mention list once offered every
// account of, no agent that is no member is asked while the workspace's
// switch is off, external or hosted: each call is logged refused, with
// nothing granted.
func TestThePortAsksNoAgentThatIsNoMemberOfAPublicChannelWhileTheWorkspaceIsOff(t *testing.T) {
	w, in := external(t, invocations.Nobody, true, chat.KindPublic)
	port, store := opted(t, w, in, true)
	store.SetMentionWithoutMembership(false)
	hosted := asking(in.Channel)
	for name, call := range map[string]chat.Invoke{"an external agent": in, "a hosted assistant": hosted} {
		got, err := port.Invoke(t.Context(), call)
		if err != nil || !got.NotAsked {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for _, logged := range store.Invocations() {
		if logged.Outcome != invocations.OutcomeRefused || logged.Grant.Reach != invocations.ReachIDs {
			t.Errorf("logged %+v", logged)
		}
	}
	store.SetMentionWithoutMembership(true)
	got, err := port.Invoke(t.Context(), in)
	if err != nil || !got.Admitted() {
		t.Errorf("the switch on: %+v, %v", got, err)
	}
}

// A person's external agent answers only where its owner is a member.
func TestThePortAsksAPersonsExternalAgentOnlyWhereItsOwnerIs(t *testing.T) {
	owner := uuid.NewV7()
	w, in := external(t, owner, true, chat.KindPrivate)
	port, _ := opted(t, w, in, true)
	got, err := port.Invoke(t.Context(), in)
	if err != nil || !got.NotAsked {
		t.Errorf("its owner no member: %+v, %v", got, err)
	}
	w, in = external(t, owner, true, chat.KindPrivate, owner)
	port, _ = opted(t, w, in, true)
	got, err = port.Invoke(t.Context(), in)
	if err != nil || !got.Admitted() {
		t.Errorf("its owner a member: %+v, %v", got, err)
	}
}

// A person's external agent its owner keeps to themselves is asked by
// its owner alone: another member's mention is logged refused and asks
// nothing; an opt-in from before the choice (members) asks it as before.
func TestThePortAsksAnAgentKeptToItsOwnerOnlyForItsOwner(t *testing.T) {
	owner := uuid.NewV7()
	w, in := external(t, owner, true, chat.KindPrivate, owner)
	port, store := opted(t, w, in, false)
	e := invocations.Envelope{AgentID: in.AgentID, Version: invocations.EnvelopeVersion, Askers: invocations.AskersOwner, OptedInBy: owner, OptedInAt: time.Now()}
	if err := store.PutOptIn(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	got, err := port.Invoke(t.Context(), in)
	logged := store.Invocations()
	if err != nil || !got.NotAsked || len(logged) != 1 || logged[0].Outcome != invocations.OutcomeRefused || logged[0].Grant.Reach != invocations.ReachIDs {
		t.Errorf("another member: %+v, %v, logged %+v", got, err, logged)
	}
	mine := in
	mine.AskerID, mine.Members = owner, []uuid.UUID{owner}
	got, err = port.Invoke(t.Context(), mine)
	if err != nil || !got.Admitted() || got.Invocation.Grant.Reach != chat.ReachMessage {
		t.Errorf("its owner: %+v, %v", got, err)
	}
	e.Askers = invocations.AskersMembers
	if err := store.PutOptIn(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	got, err = port.Invoke(t.Context(), in)
	if err != nil || !got.Admitted() {
		t.Errorf("members: %+v, %v", got, err)
	}
}

// In a direct or group conversation an external agent reads the
// conversation only once every person there said yes: a member who has
// not, or whose yes a hold kept after their erasure, leaves the message.
func TestThePortGrantsAnExternalAgentTheConversationOnlyWithEveryYes(t *testing.T) {
	other, later := uuid.NewV7(), uuid.NewV7()
	cases := map[string]struct {
		members []uuid.UUID
		yes     func(in chat.Invoke) []invocations.Consent
		want    chat.Reach
	}{
		"everyone said yes": {[]uuid.UUID{other}, func(in chat.Invoke) []invocations.Consent {
			return []invocations.Consent{{MemberID: in.AskerID}, {MemberID: other}}
		}, chat.ReachConversation},
		"one joined later": {[]uuid.UUID{other, later}, func(in chat.Invoke) []invocations.Consent {
			return []invocations.Consent{{MemberID: in.AskerID}, {MemberID: other}}
		}, chat.ReachMessage},
		"one yes erased for a hold": {[]uuid.UUID{other}, func(in chat.Invoke) []invocations.Consent {
			return []invocations.Consent{{MemberID: in.AskerID}, {MemberID: other, ErasedAt: time.Now()}}
		}, chat.ReachMessage},
	}
	for name, c := range cases {
		w, in := external(t, invocations.Nobody, true, chat.KindDirect, c.members...)
		port, store := opted(t, w, in, true)
		for _, yes := range c.yes(in) {
			yes.ChannelID, yes.AgentID, yes.SaidAt = in.Channel.ID, in.AgentID, time.Now()
			if err := store.SayYes(t.Context(), yes); err != nil {
				t.Fatal(err)
			}
			if !yes.ErasedAt.IsZero() {
				keepErased(t, store, yes)
			}
		}
		got, err := port.Invoke(t.Context(), in)
		if err != nil || !got.Admitted() || got.Invocation.Grant.Reach != c.want {
			t.Errorf("%s: %+v, %v; want %s", name, got, err, c.want)
		}
	}
}

// keepErased marks yes as one a hold keeps after its member's erasure.
func keepErased(t *testing.T, store *invocationstest.Store, yes invocations.Consent) {
	t.Helper()
	held := &invocationstest.Holds{}
	held.Scope.Channels = []uuid.UUID{yes.ChannelID}
	s := invocations.NewService(invocations.Ports{Store: store, Holds: held.Held})
	if err := s.ErasePerson(t.Context(), yes.MemberID); err != nil {
		t.Fatal(err)
	}
}

// With a guest among the members an agent that is no member reads no
// more than the guest does: the conversation, but none of its documents,
// which no operation open to a guest reads (docs/explanation/guests.md); without a guest
// the policy's documents stay, and the asker's own reads cap it either
// way.
func TestThePortCapsAGrantByWhatAGuestReads(t *testing.T) {
	guest := uuid.NewV7()
	documents := invocations.Grant{Reach: invocations.ReachConversation, Documents: true}
	for _, c := range []struct {
		name       string
		guesting   []uuid.UUID
		askerReads chat.Grant
		want       chat.Grant
	}{
		{"a guest member", []uuid.UUID{guest}, chat.Grant{Reach: chat.ReachConversation, Documents: true}, chat.Grant{Reach: chat.ReachConversation}},
		{"no guest", nil, chat.Grant{Reach: chat.ReachConversation, Documents: true}, chat.Grant{Reach: chat.ReachConversation, Documents: true}},
		{"a guest, an asker reading the thread", []uuid.UUID{guest}, chat.Grant{Reach: chat.ReachThread}, chat.Grant{Reach: chat.ReachThread}},
	} {
		w, in := external(t, invocations.Nobody, true, chat.KindPrivate, guest)
		w.people.Guesting = c.guesting
		port, store := opted(t, w, in, true)
		err := store.SetPolicy(t.Context(), invocations.Policy{ChannelID: in.Channel.ID, AgentID: in.AgentID, Grant: documents, SetBy: in.AskerID, SetAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		in.AskerReads = c.askerReads
		got, err := port.Invoke(t.Context(), in)
		if err != nil || got.Invocation.Grant != c.want {
			t.Errorf("%s: %+v, %v", c.name, got.Invocation.Grant, err)
		}
	}
}

// An external agent reads where it is no member only while its call
// presents its invocation's live read handle with its own key: not with
// its key alone, not from a browser session, not beside
// Aiyori-Owner-Access, not once its reply closed.
func TestAnExternalAgentReadsOnlyWithItsHandle(t *testing.T) {
	w, in := external(t, invocations.Nobody, true, chat.KindPrivate)
	port, store := opted(t, w, in, true)
	got, err := port.Invoke(t.Context(), in)
	if err != nil || !got.Admitted() {
		t.Fatalf("invoked %+v, %v", got, err)
	}
	handed, _, err := invocations.NewService(invocations.Ports{Store: store}).Hand(t.Context(), store.Invocations()[0].ID)
	token := handed.Token
	if err != nil {
		t.Fatal(err)
	}
	key := identity.Principal{UserID: in.AgentID, KeyID: uuid.NewV7(), Invocation: token}
	reads := func(p identity.Principal) int {
		t.Helper()
		open, err := port.Open(identity.WithPrincipal(t.Context(), p), in.AgentID, in.Channel.ID)
		if err != nil {
			t.Fatal(err)
		}
		return len(open)
	}
	if n := reads(key); n != 1 {
		t.Errorf("with its handle and key: %d", n)
	}
	alone := key
	alone.Invocation = ""
	session := key
	session.KeyID, session.SessionID = uuid.UUID{}, uuid.NewV7()
	owner := key
	owner.Reading = &identity.OwnerReading{Owner: uuid.NewV7()}
	wrong := key
	wrong.Invocation = token + "x"
	for name, p := range map[string]identity.Principal{"its key alone": alone, "a session": session, "with the owner's access": owner, "another token": wrong} {
		if n := reads(p); n != 0 {
			t.Errorf("%s reads %d", name, n)
		}
	}
	if err := port.Closed(t.Context(), in.ReplyID, chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if n := reads(key); n != 0 {
		t.Errorf("after its reply closed: %d", n)
	}
}
