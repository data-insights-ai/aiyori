// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grants_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

var everything = grants.Grant{Reach: grants.Conversation, Documents: true}

// asked is a member's mention of an organization's agent of rt in a
// channel of kind where the workspace allows mention without membership
// and everyone reads everything.
func asked(rt runtime.Runtime, kind grants.Kind) grants.Request {
	return grants.Request{
		Runtime: rt, Kind: kind, AskerMember: true, Workspace: true,
		AskerReads: everything, OwnerReads: everything, GuestReads: everything,
	}
}

func with(r grants.Request, change func(*grants.Request)) grants.Request {
	change(&r)
	return r
}

func admitted(t *testing.T, r grants.Request, want grants.Grant) {
	t.Helper()
	got := grants.Admit(r)
	if !got.Admitted() || got.Member || got.Grant != want {
		t.Errorf("%+v: got %+v, want %+v", r, got, want)
	}
}

func refused(t *testing.T, r grants.Request, want grants.Reason) {
	t.Helper()
	got := grants.Admit(r)
	if got.Admitted() || got.Refused != want || got.Grant != (grants.Grant{}) {
		t.Errorf("%+v: got %+v, want refused as %q", r, got, want)
	}
}

var runtimes = []runtime.Runtime{runtime.Hosted, runtime.External, runtime.None}

// A member is reached as today, needing no grant.
func TestAMemberIsReachedAsToday(t *testing.T) {
	for _, rt := range runtimes {
		got := grants.Admit(with(asked(rt, grants.Channel), func(r *grants.Request) { r.AgentMember, r.Workspace = true, false }))
		if !got.Admitted() || !got.Member {
			t.Errorf("%s: %+v", rt, got)
		}
	}
}

// An encrypted conversation refuses every runtime, in every kind.
func TestAnEncryptedConversationRefusesEveryRuntime(t *testing.T) {
	for _, rt := range runtimes {
		for _, kind := range []grants.Kind{grants.Channel, grants.Direct, grants.Group} {
			refused(t, with(asked(rt, kind), func(r *grants.Request) { r.Encrypted = true }), grants.ReasonEncrypted)
		}
	}
}

// An agent of runtime none, or of none known, is never invoked without
// membership.
func TestRuntimeNoneIsNeverInvokedWithoutMembership(t *testing.T) {
	for _, kind := range []grants.Kind{grants.Channel, grants.Direct} {
		refused(t, asked(runtime.None, kind), grants.ReasonNotInvocable)
		refused(t, asked("", kind), grants.ReasonNotInvocable)
	}
}

// A guest never asks an agent that is no member, and an asker must be a
// member.
func TestOnlyAMemberWhoIsNoGuestAsks(t *testing.T) {
	for _, rt := range []runtime.Runtime{runtime.Hosted, runtime.External} {
		for _, kind := range []grants.Kind{grants.Channel, grants.Direct} {
			refused(t, with(asked(rt, kind), func(r *grants.Request) { r.AskerGuest = true }), grants.ReasonGuest)
			refused(t, with(asked(rt, kind), func(r *grants.Request) { r.AskerMember = false }), grants.ReasonAskerNotMember)
		}
	}
}

func TestAnUnknownConversationIsRefused(t *testing.T) {
	refused(t, asked(runtime.Hosted, "thread"), grants.ReasonUnknown)
}

// While integrations is off no external agent is invoked, and the asker
// is told it is unreachable.
func TestIntegrationsOffRefusesExternalAgents(t *testing.T) {
	for _, kind := range []grants.Kind{grants.Channel, grants.Direct} {
		r := with(asked(runtime.External, kind), func(r *grants.Request) { r.IntegrationsOff = true })
		refused(t, r, grants.ReasonModuleOff)
		got := grants.Admit(r)
		if !got.Refused.Unreachable() {
			t.Errorf("%s: not unreachable", kind)
		}
	}
	admitted(t, with(asked(runtime.Hosted, grants.Channel), func(r *grants.Request) { r.IntegrationsOff = true }), grants.Grant{Reach: grants.Thread})
}

// A person's external agent answers only where its owner is a member.
func TestAPersonsExternalAgentNeedsItsOwnerAsMember(t *testing.T) {
	r := with(asked(runtime.External, grants.Channel), func(r *grants.Request) { r.PersonsAgent, r.Askers = true, runtime.AskersMembers })
	refused(t, r, grants.ReasonOwnerNotMember)
	r.OwnerMember = true
	admitted(t, r, grants.Grant{Reach: grants.Message})
	// A person's hosted assistant keeps today's reach, owner or not.
	admitted(t, with(asked(runtime.Hosted, grants.Direct), func(r *grants.Request) { r.PersonsAgent = true }),
		grants.Grant{Reach: grants.Conversation})
}

// Who the owner of a person's external agent lets ask it: only the owner,
// in every kind of conversation the owner is a member of, unless the
// owner chose members; a choice this release does not know, or none, is
// only the owner. The organization's agent and a hosted one ignore it.
func TestAPersonsExternalAgentIsAskedByWhomItsOwnerChose(t *testing.T) {
	for _, kind := range []grants.Kind{grants.Channel, grants.Direct, grants.Group} {
		for _, c := range []struct {
			askers runtime.Askers
			owner  bool
			want   grants.Reason
		}{
			{runtime.AskersOwner, true, ""},
			{runtime.AskersOwner, false, grants.ReasonAskerNotOwner},
			{runtime.AskersMembers, true, ""},
			{runtime.AskersMembers, false, ""},
			{"", true, ""},
			{"", false, grants.ReasonAskerNotOwner},
			{runtime.AskersEveryone, false, grants.ReasonAskerNotOwner},
			{"anyone", false, grants.ReasonAskerNotOwner},
		} {
			r := with(asked(runtime.External, kind), func(r *grants.Request) {
				r.PersonsAgent, r.OwnerMember, r.Askers, r.AskerOwner = true, true, c.askers, c.owner
			})
			if c.want != "" {
				refused(t, r, c.want)
				continue
			}
			admitted(t, r, grants.Grant{Reach: grants.Message})
		}
		// The owner no member refuses first, whoever asks.
		refused(t, with(asked(runtime.External, kind), func(r *grants.Request) { r.PersonsAgent, r.Askers = true, runtime.AskersOwner }),
			grants.ReasonOwnerNotMember)
		// An admitted owner's call keeps every limit of the grant.
		admitted(t, with(asked(runtime.External, kind), func(r *grants.Request) {
			r.PersonsAgent, r.OwnerMember, r.Askers, r.AskerOwner = true, true, runtime.AskersOwner, true
			r.Policy, r.AskerReads, r.OwnerReads = &everything, grants.Grant{Reach: grants.Thread}, grants.Grant{Reach: grants.Message}
		}), grants.Grant{Reach: grants.Message})
	}
	for _, rt := range []runtime.Runtime{runtime.External, runtime.Hosted} {
		r := with(asked(rt, grants.Channel), func(r *grants.Request) { r.Askers = runtime.AskersOwner })
		want, _ := grants.Default(rt)
		admitted(t, r, want)
	}
	admitted(t, with(asked(runtime.Hosted, grants.Channel), func(r *grants.Request) { r.PersonsAgent, r.Askers = true, runtime.AskersOwner }),
		grants.Grant{Reach: grants.Thread})
}

// The workspace's switch, off by default, and the conversation's, which
// only turns it off, hold external agents everywhere and hosted ones in
// channels.
func TestTheSwitchesHoldMentionWithoutMembership(t *testing.T) {
	for _, r := range []grants.Request{
		asked(runtime.External, grants.Channel), asked(runtime.External, grants.Direct),
		asked(runtime.External, grants.Group), asked(runtime.Hosted, grants.Channel),
	} {
		refused(t, with(r, func(r *grants.Request) { r.Workspace = false }), grants.ReasonWorkspaceOff)
		refused(t, with(r, func(r *grants.Request) { r.SwitchedOff = true }), grants.ReasonConversationOff)
	}
	got := grants.Admit(grants.Request{Runtime: runtime.External, Kind: grants.Channel, AskerMember: true})
	if got.Admitted() {
		t.Error("admitted with the workspace's switch at its default")
	}
}

// An external agent reads the message unless a channel's policy says
// otherwise.
func TestAnExternalAgentReadsTheMessageOrTheChannelsPolicy(t *testing.T) {
	r := asked(runtime.External, grants.Channel)
	admitted(t, r, grants.Grant{Reach: grants.Message})
	for _, policy := range []grants.Grant{{Reach: grants.Thread}, {Reach: grants.IDs}, everything} {
		admitted(t, with(r, func(r *grants.Request) { r.Policy = &policy }), policy)
	}
	// A policy is a channel's: in a direct conversation only yeses count.
	admitted(t, with(asked(runtime.External, grants.Direct), func(r *grants.Request) { r.Policy = &everything }),
		grants.Grant{Reach: grants.Message})
}

// In a direct or group conversation an external agent reads the
// conversation only once every member now said a yes that counts.
func TestEveryMembersYesWidensAnExternalAgentsGrant(t *testing.T) {
	a, b, later := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	yes := func(ids ...uuid.UUID) []grants.Yes {
		var out []grants.Yes
		for _, id := range ids {
			out = append(out, grants.Yes{Member: id})
		}
		return out
	}
	message, conversation := grants.Grant{Reach: grants.Message}, grants.Grant{Reach: grants.Conversation}
	for _, tc := range []struct {
		name    string
		members []uuid.UUID
		yeses   []grants.Yes
		want    grants.Grant
	}{
		{"everyone said yes", []uuid.UUID{a, b}, yes(a, b), conversation},
		{"one has not", []uuid.UUID{a, b}, yes(a), message},
		{"nobody has", []uuid.UUID{a, b}, nil, message},
		{"a member joined later", []uuid.UUID{a, b, later}, yes(a, b), message},
		{"an erased yes kept for a hold", []uuid.UUID{a, b}, append(yes(a), grants.Yes{Member: b, Erased: true}), message},
		{"a yes of who left does not stand in", []uuid.UUID{a, b}, yes(a, later), message},
		{"no members known", nil, yes(a), message},
	} {
		for _, kind := range []grants.Kind{grants.Direct, grants.Group} {
			t.Run(tc.name+" in "+string(kind), func(t *testing.T) {
				admitted(t, with(asked(runtime.External, kind), func(r *grants.Request) { r.Members, r.Yeses = tc.members, tc.yeses }), tc.want)
			})
		}
	}
	// Yeses widen nothing in a channel; its owners' policy does.
	admitted(t, with(asked(runtime.External, grants.Channel), func(r *grants.Request) { r.Members, r.Yeses = []uuid.UUID{a}, yes(a) }), message)
}

// A hosted agent answers a mention in a direct or group conversation as
// today: the conversation, behind no switch.
func TestAHostedAgentReadsADirectConversationAsToday(t *testing.T) {
	for _, kind := range []grants.Kind{grants.Direct, grants.Group} {
		admitted(t, with(asked(runtime.Hosted, kind), func(r *grants.Request) {
			r.Workspace, r.SwitchedOff, r.AssistantOff, r.AssistantsOff, r.IntegrationsOff = false, true, true, true, true
		}), grants.Grant{Reach: grants.Conversation})
	}
}

// In a channel it is no member of, a hosted agent needs the assistant
// module and the channel's assistants on, and reads the thread unless the
// policy says otherwise.
func TestAHostedAgentInAChannelItIsNotIn(t *testing.T) {
	r := asked(runtime.Hosted, grants.Channel)
	admitted(t, r, grants.Grant{Reach: grants.Thread})
	admitted(t, with(r, func(r *grants.Request) { r.Policy = &grants.Grant{Reach: grants.Message} }), grants.Grant{Reach: grants.Message})
	refused(t, with(r, func(r *grants.Request) { r.AssistantsOff = true }), grants.ReasonAssistantsOff)
	off := with(r, func(r *grants.Request) { r.AssistantOff = true })
	refused(t, off, grants.ReasonModuleOff)
	got := grants.Admit(off)
	if !got.Refused.Unreachable() {
		t.Error("the assistant module off is not unreachable")
	}
	admitted(t, with(asked(runtime.External, grants.Channel), func(r *grants.Request) { r.AssistantOff, r.AssistantsOff = true, true }),
		grants.Grant{Reach: grants.Message})
}

// The default grant an agent's list shows is the one a channel without
// a policy admits; none for an agent never asked where it is no member.
func TestTheDefaultGrantIsWhatAChannelWithoutAPolicyAdmits(t *testing.T) {
	for _, rt := range []runtime.Runtime{runtime.Hosted, runtime.External} {
		want, ok := grants.Default(rt)
		if !ok {
			t.Fatalf("%s: no default grant", rt)
		}
		admitted(t, asked(rt, grants.Channel), want)
	}
	if g, ok := grants.Default(runtime.None); ok {
		t.Errorf("none has a default grant: %+v", g)
	}
}

// A grant never reaches beyond what the asker reads, for a person's
// external agent what its owner reads, and with a guest member what a
// guest reads.
func TestAGrantIsCappedByWhoReads(t *testing.T) {
	thread, message := grants.Grant{Reach: grants.Thread}, grants.Grant{Reach: grants.Message}
	policy := func(r *grants.Request) { r.Policy = &everything }
	external := with(asked(runtime.External, grants.Channel), policy)
	admitted(t, external, everything)
	admitted(t, with(external, func(r *grants.Request) { r.AskerReads = thread }), thread)
	admitted(t, with(external, func(r *grants.Request) { r.AskerReads = grants.Grant{} }), grants.Grant{Reach: grants.IDs})
	admitted(t, with(external, func(r *grants.Request) {
		r.PersonsAgent, r.OwnerMember, r.AskerOwner, r.OwnerReads = true, true, true, message
	}), message)
	admitted(t, with(external, func(r *grants.Request) {
		r.PersonsAgent, r.OwnerMember, r.Askers, r.OwnerReads = true, true, runtime.AskersMembers, message
	}), message)
	admitted(t, with(external, func(r *grants.Request) { r.OwnerReads = message }), everything)
	admitted(t, with(external, func(r *grants.Request) { r.GuestMember, r.GuestReads = true, thread }), thread)
	admitted(t, with(external, func(r *grants.Request) { r.GuestReads = message }), everything)

	direct := asked(runtime.Hosted, grants.Direct)
	conversation := grants.Grant{Reach: grants.Conversation}
	admitted(t, with(direct, func(r *grants.Request) { r.AskerReads = thread }), thread)
	admitted(t, with(direct, func(r *grants.Request) { r.GuestMember, r.GuestReads = true, message }), message)
	admitted(t, with(direct, func(r *grants.Request) { r.PersonsAgent, r.OwnerReads = true, grants.Grant{Reach: grants.IDs} }), conversation)
	admitted(t, with(asked(runtime.Hosted, grants.Channel), func(r *grants.Request) { r.GuestMember, r.GuestReads = true, message }), message)
}

// Documents are read only where the grant and every limit read them, and
// an unknown reach leaves ids only.
func TestWithinKeepsTheLesserOfBoth(t *testing.T) {
	docs := grants.Grant{Reach: grants.Thread, Documents: true}
	for _, tc := range []struct{ g, limit, want grants.Grant }{
		{everything, docs, docs},
		{docs, grants.Grant{Reach: grants.Conversation}, grants.Grant{Reach: grants.Thread}},
		{grants.Grant{Reach: grants.Message}, everything, grants.Grant{Reach: grants.Message}},
		{everything, grants.Grant{Reach: "all"}, grants.Grant{Reach: grants.IDs}},
		{grants.Grant{Reach: "all"}, everything, grants.Grant{Reach: grants.IDs}},
	} {
		got := tc.g.Within(tc.limit)
		if got != tc.want {
			t.Errorf("%+v within %+v is %+v, want %+v", tc.g, tc.limit, got, tc.want)
		}
	}
}

func TestOnlyASwitchedOffModuleIsUnreachable(t *testing.T) {
	for _, r := range []grants.Reason{grants.ReasonEncrypted, grants.ReasonGuest, grants.ReasonWorkspaceOff, grants.ReasonNotInvocable} {
		if r.Unreachable() {
			t.Errorf("%s is unreachable", r)
		}
	}
}
