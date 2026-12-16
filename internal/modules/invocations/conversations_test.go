// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// operating is a world for the operations: a channel with an owner and a
// member, a direct conversation of two people and a service account (bot),
// a channel bot created and owns, an encrypted channel, and an admin who
// is in none.
type operating struct {
	handled
	channels                          *invocationstest.Channels
	owner, member, admin, ada, bob    uuid.UUID
	bot                               uuid.UUID
	channel, direct, encrypted, agent uuid.UUID
	botsChannel                       uuid.UUID
}

func operations(t *testing.T) operating {
	t.Helper()
	o := operating{handled: handling(t), channels: invocationstest.NewChannels()}
	for _, id := range []*uuid.UUID{&o.owner, &o.member, &o.admin, &o.ada, &o.bob, &o.bot, &o.channel, &o.direct, &o.encrypted, &o.agent, &o.botsChannel} {
		*id = uuid.NewV7()
	}
	o.channels.Add(chat.Channel{ID: o.botsChannel, Kind: chat.KindPublic}, map[uuid.UUID]chat.Role{o.bot: chat.RoleOwner, o.member: chat.RoleMember})
	// Public, so the admin who is no member reads it, as chat lets them.
	o.channels.Add(chat.Channel{ID: o.channel, Kind: chat.KindPublic}, map[uuid.UUID]chat.Role{o.owner: chat.RoleOwner, o.member: chat.RoleMember})
	_, key := chat.DirectKey([]uuid.UUID{o.ada, o.bob, o.bot})
	o.channels.Add(chat.Channel{ID: o.direct, Kind: chat.KindDirect, DirectKey: key},
		map[uuid.UUID]chat.Role{o.ada: chat.RoleMember, o.bob: chat.RoleMember, o.bot: chat.RoleMember})
	o.channels.Add(chat.Channel{ID: o.encrypted, Kind: chat.KindPrivate, Encrypted: true}, map[uuid.UUID]chat.Role{o.owner: chat.RoleOwner})
	o.s = invocations.NewService(o.ports())
	return o
}

// ports are the service's ports in the world: o.agent and o.bot are
// active service accounts, the people persons, and the channels' members
// as Add gave them.
func (o operating) ports() invocations.Ports {
	kinds := map[uuid.UUID]identity.Kind{o.agent: identity.KindService, o.bot: identity.KindService}
	for _, id := range []uuid.UUID{o.owner, o.member, o.admin, o.ada, o.bob} {
		kinds[id] = identity.KindPerson
	}
	return invocations.Ports{
		Store: o.store, Channels: o.channels, People: invocationstest.People{Agents: []uuid.UUID{o.bot}}, Now: o.clock.Now,
		Owners: invocationstest.Owners{}, Holds: (&invocationstest.Holds{}).Held,
		Accounts: invocationstest.Accounts{Of: kinds},
		Members: invocationstest.Members{
			o.botsChannel: {o.bot, o.member}, o.channel: {o.owner, o.member},
			o.direct: {o.ada, o.bob, o.bot}, o.encrypted: {o.owner},
		},
	}
}

// as is a browser session of id, an admin when admin.
func as(t *testing.T, id uuid.UUID, admin bool) context.Context {
	role := identity.RoleMember
	if admin {
		role = identity.RoleAdmin
	}
	return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()})
}

// openIn opens an external call of agent in channel with its handle.
func (o operating) openIn(t *testing.T, agent, channel uuid.UUID) invocations.Invocation {
	t.Helper()
	inv := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: agent, AskerID: o.member, ChannelID: channel, MessageID: uuid.NewV7(),
		Trigger: invocations.TriggerMention, Hops: 1, Grant: invocations.Grant{Reach: invocations.ReachMessage},
		Runtime: invocations.RuntimeExternal, Host: "agent.example", CreatedAt: o.clock.now,
	}
	err := o.store.OpenInvocation(t.Context(), inv)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = o.s.Issue(t.Context(), inv)
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

// ended checks that inv's call closed and its handle ended for reason.
func (o operating) ended(t *testing.T, inv invocations.Invocation, reason invocations.EndReason) {
	t.Helper()
	got, _ := o.store.Invocation(t.Context(), inv.ID)
	h, _, _ := o.store.HandleOf(t.Context(), inv.ID)
	if got.Outcome == "" || h.EndReason != reason {
		t.Errorf("the call %q, its handle ended for %q, want %q", got.Outcome, h.EndReason, reason)
	}
}

// open checks that inv's call is still open with a live handle.
func (o operating) open(t *testing.T, inv invocations.Invocation) {
	t.Helper()
	got, _ := o.store.Invocation(t.Context(), inv.ID)
	h, _, _ := o.store.HandleOf(t.Context(), inv.ID)
	if got.Outcome != "" || !h.EndedAt.IsZero() {
		t.Errorf("the call %q, its handle ended for %q", got.Outcome, h.EndReason)
	}
}

// Only an admin who is a person turns the workspace's switch, never a
// service account with the admin role; everyone signed in reads it; off
// ends every external agent's handle at once and closes its call.
func TestTheWorkspaceSwitchIsAnAdminsAndOffEndsEveryHandle(t *testing.T) {
	o := operations(t)
	_, err := o.s.SetMentionWithoutMembership(as(t, o.member, false), true)
	if !errors.Is(err, invocations.ErrForbidden) {
		t.Errorf("a member turned it on: %v", err)
	}
	_, err = o.s.SetMentionWithoutMembership(as(t, o.bot, true), true)
	if !errors.Is(err, invocations.ErrForbidden) {
		t.Errorf("an admin service account turned it on: %v", err)
	}
	on, err := o.s.SetMentionWithoutMembership(as(t, o.admin, true), true)
	if err != nil || !on {
		t.Fatalf("an admin: %v, %v", on, err)
	}
	read, err := o.s.MentionWithoutMembership(as(t, o.member, false))
	if err != nil || !read {
		t.Errorf("a member reads %v, %v", read, err)
	}
	inv := o.openIn(t, o.agent, o.channel)
	_, err = o.s.SetMentionWithoutMembership(as(t, o.admin, true), false)
	if err != nil {
		t.Fatal(err)
	}
	o.ended(t, inv, invocations.EndWorkspaceOff)
}

// A channel's owner or an admin turns its switch, a person of a direct
// conversation theirs, nobody else; off ends the handles there and
// closes their calls, and on again leaves the workspace's say.
func TestAConversationsSwitchIsItsOwnersAndOffEndsItsHandles(t *testing.T) {
	o := operations(t)
	for name, c := range map[string]struct {
		ctx     context.Context
		channel uuid.UUID
		want    error
	}{
		"a member of the channel":       {as(t, o.member, false), o.channel, invocations.ErrForbidden},
		"an agent of the direct one":    {as(t, o.bot, false), o.direct, invocations.ErrForbidden},
		"an agent owning a channel":     {as(t, o.bot, false), o.botsChannel, invocations.ErrForbidden},
		"an encrypted channel's owner":  {as(t, o.owner, false), o.encrypted, invocations.ErrConflict},
		"someone outside the channel":   {as(t, o.bob, false), o.channel, invocations.ErrForbidden},
		"someone outside the encrypted": {as(t, o.bob, false), o.encrypted, chat.ErrNotFound},
	} {
		_, err := o.s.SwitchConversation(c.ctx, c.channel, true)
		if c.want != nil && !errors.Is(err, c.want) || c.want == nil && err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, _ = o.store.TurnOn(t.Context(), o.direct)
	for name, c := range map[string]struct {
		ctx     context.Context
		channel uuid.UUID
	}{
		"the channel's owner":      {as(t, o.owner, false), o.channel},
		"an admin":                 {as(t, o.admin, true), o.channel},
		"a person of a direct one": {as(t, o.ada, false), o.direct},
	} {
		inv, other := o.openIn(t, o.agent, c.channel), o.openIn(t, o.agent, o.encrypted)
		got, err := o.s.SwitchConversation(c.ctx, c.channel, true)
		if err != nil || !got.SwitchedOff {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		o.ended(t, inv, invocations.EndConversationOff)
		o.open(t, other)
		got, err = o.s.SwitchConversation(c.ctx, c.channel, false)
		if err != nil || got.SwitchedOff {
			t.Errorf("%s turns it on: %+v, %v", name, got, err)
		}
	}
}

// A channel's owner sets and removes an agent's grant there, which ends
// that agent's handles there; a member may not, nor an agent that owns
// the channel, a direct conversation has none, and a grant is one of the
// four.
func TestAChannelsOwnerSetsAnAgentsPolicy(t *testing.T) {
	o := operations(t)
	thread := invocations.Grant{Reach: invocations.ReachThread, Documents: true}
	_, err := o.s.SetPolicy(as(t, o.member, false), o.channel, o.agent, thread)
	if !errors.Is(err, invocations.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	_, err = o.s.SetPolicy(as(t, o.bot, false), o.botsChannel, o.agent, thread)
	if !errors.Is(err, invocations.ErrForbidden) {
		t.Errorf("an agent owning the channel: %v", err)
	}
	_, err = o.s.SetPolicy(as(t, o.ada, false), o.direct, o.agent, thread)
	if !errors.Is(err, invocations.ErrConflict) {
		t.Errorf("a direct conversation: %v", err)
	}
	_, err = o.s.SetPolicy(as(t, o.owner, false), o.channel, o.agent, invocations.Grant{Reach: "everything"})
	if !errors.Is(err, invocations.ErrInvalidInput) {
		t.Errorf("an unknown grant: %v", err)
	}
	inv, elsewhere, other := o.openIn(t, o.agent, o.channel), o.openIn(t, o.agent, o.direct), o.openIn(t, uuid.NewV7(), o.channel)
	p, err := o.s.SetPolicy(as(t, o.owner, false), o.channel, o.agent, thread)
	if err != nil || p.Grant != thread || p.SetBy != o.owner {
		t.Fatalf("the owner: %+v, %v", p, err)
	}
	o.ended(t, inv, invocations.EndPolicyOff)
	o.open(t, elsewhere)
	o.open(t, other)
	conv, err := o.s.ConversationOf(as(t, o.member, false), o.channel)
	if err != nil || len(conv.Policies) != 1 || conv.Policies[0].Grant != thread {
		t.Errorf("the conversation %+v, %v", conv, err)
	}
	again := o.openIn(t, o.agent, o.channel)
	err = o.s.RemovePolicy(as(t, o.admin, true), o.channel, o.agent)
	if err != nil {
		t.Fatal(err)
	}
	o.ended(t, again, invocations.EndPolicyOff)
	err = o.s.RemovePolicy(as(t, o.owner, false), o.channel, o.agent)
	if err != nil {
		t.Errorf("removed twice: %v", err)
	}
}

// A revocation repeated, as a retry after a failure, ends what is still
// open instead of refusing: each run ends the handle a call got in
// between, and the first run's change stays as it was.
func TestARevocationRepeatedStillEndsTheHandles(t *testing.T) {
	o := operations(t)
	_, err := o.s.SetMentionWithoutMembership(as(t, o.admin, true), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		channel uuid.UUID
		reason  invocations.EndReason
		revoke  func() error
	}{
		{"a grant removed", o.channel, invocations.EndPolicyOff, func() error { return o.s.RemovePolicy(as(t, o.owner, false), o.channel, o.agent) }},
		{"a yes withdrawn", o.direct, invocations.EndConsentWithdrawn, func() error { return o.s.WithdrawConsent(as(t, o.ada, false), o.direct, o.agent) }},
		{"the conversation off", o.channel, invocations.EndConversationOff, func() error {
			_, err := o.s.SwitchConversation(as(t, o.owner, false), o.channel, true)
			return err
		}},
		{"the workspace off", o.channel, invocations.EndWorkspaceOff, func() error {
			_, err := o.s.SetMentionWithoutMembership(as(t, o.admin, true), false)
			return err
		}},
	} {
		for run := range 2 {
			inv := o.openIn(t, o.agent, c.channel)
			err := c.revoke()
			if err != nil {
				t.Fatalf("%s, run %d: %v", c.name, run+1, err)
			}
			o.ended(t, inv, c.reason)
		}
	}
}

// A person of a direct conversation says yes to an agent there and
// withdraws it, which ends the agent's handles there; an agent in the
// conversation, someone outside it and a channel's member say nothing.
func TestAPersonSaysYesAndWithdrawsIt(t *testing.T) {
	o := operations(t)
	for name, c := range map[string]struct {
		ctx     context.Context
		channel uuid.UUID
		want    error
	}{
		"an agent in the conversation": {as(t, o.bot, false), o.direct, invocations.ErrForbidden},
		"someone outside it":           {as(t, o.owner, false), o.direct, chat.ErrNotFound},
		"a channel's member":           {as(t, o.member, false), o.channel, invocations.ErrConflict},
	} {
		_, err := o.s.Consent(c.ctx, c.channel, o.agent)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	yes, err := o.s.Consent(as(t, o.ada, false), o.direct, o.agent)
	if err != nil || yes.MemberID != o.ada || !yes.SaidAt.Equal(o.clock.now) {
		t.Fatalf("ada's yes %+v, %v", yes, err)
	}
	o.clock.now = o.clock.now.Add(time.Minute)
	again, err := o.s.Consent(as(t, o.ada, false), o.direct, o.agent)
	if err != nil || !again.SaidAt.Equal(yes.SaidAt) {
		t.Errorf("a second yes %+v, %v", again, err)
	}
	conv, err := o.s.ConversationOf(as(t, o.bob, false), o.direct)
	if err != nil || len(conv.Consents) != 1 || conv.Consents[0].MemberID != o.ada {
		t.Errorf("the conversation %+v, %v", conv, err)
	}
	inv := o.openIn(t, o.agent, o.direct)
	err = o.s.WithdrawConsent(as(t, o.ada, false), o.direct, o.agent)
	if err != nil {
		t.Fatal(err)
	}
	o.ended(t, inv, invocations.EndConsentWithdrawn)
	err = o.s.WithdrawConsent(as(t, o.ada, false), o.direct, o.agent)
	if err != nil {
		t.Errorf("withdrawn twice: %v", err)
	}
}
