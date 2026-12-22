// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// owned is a world of a person's service account (mine) and the
// organization's (ours), each with a webhook to agent.example, and a
// conversation (in) the owner is a member of.
type owned struct {
	handled
	webhooks       invocationstest.Webhooks
	person, other  uuid.UUID
	mine, ours, in uuid.UUID
	members        invocationstest.Members
}

func ownership(t *testing.T) owned {
	t.Helper()
	o := owned{handled: handling(t), person: uuid.NewV7(), other: uuid.NewV7(), mine: uuid.NewV7(), ours: uuid.NewV7(), in: uuid.NewV7()}
	o.webhooks = invocationstest.Webhooks{Hosts: map[uuid.UUID]string{o.mine: "agent.example", o.ours: "agent.example"}}
	o.members = invocationstest.Members{o.in: {o.person}}
	o.s = invocations.NewService(invocations.Ports{
		Store: o.store, Now: o.clock.Now, Webhooks: o.webhooks, Members: o.members,
		Owners: invocationstest.Owners{o.person: {o.mine}},
		Agents: invocationstest.Agents{
			o.mine: {Account: invocations.Account{Kind: identity.KindService}, Owner: o.person},
			o.ours: {Account: invocations.Account{Kind: identity.KindService}, Owner: invocations.Nobody},
		},
	})
	return o
}

// The owner opts their agent in from a browser session, to this
// envelope's version only; a key, another person and a member for the
// organization's agent may not; an admin opts the organization's in.
// Opting out turns the agent none and closes its open calls.
func TestTheOwnerOptsTheirAgentInAndOut(t *testing.T) {
	o := ownership(t)
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: o.person, Role: identity.RoleMember, KeyID: uuid.NewV7()})
	for name, c := range map[string]struct {
		err   error
		check func() error
	}{
		"with a key": {invocations.ErrForbidden, func() error { _, err := o.s.OptIn(key, o.mine, invocations.EnvelopeVersion, ""); return err }},
		"another version": {invocations.ErrInvalidInput, func() error {
			_, err := o.s.OptIn(as(t, o.person, false), o.mine, invocations.EnvelopeVersion+1, "")
			return err
		}},
		"another person": {invocations.ErrNotFound, func() error {
			_, err := o.s.OptIn(as(t, o.other, false), o.mine, invocations.EnvelopeVersion, "")
			return err
		}},
		"a member for the organization's": {invocations.ErrNotFound, func() error {
			_, err := o.s.OptIn(as(t, o.person, false), o.ours, invocations.EnvelopeVersion, "")
			return err
		}},
		"an admin for a person's": {invocations.ErrNotFound, func() error {
			_, err := o.s.OptIn(as(t, o.other, true), o.mine, invocations.EnvelopeVersion, "")
			return err
		}},
	} {
		if err := c.check(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	e, err := o.s.OptIn(as(t, o.person, false), o.mine, invocations.EnvelopeVersion, "")
	if err != nil || e.OptedInBy != o.person {
		t.Fatalf("the owner: %+v, %v", e, err)
	}
	_, err = o.s.OptIn(as(t, o.other, true), o.ours, invocations.EnvelopeVersion, "")
	if err != nil {
		t.Errorf("an admin for the organization's: %v", err)
	}
	d, err := o.s.Describe(t.Context(), o.mine, identity.KindService)
	if err != nil || d.Runtime != invocations.RuntimeExternal {
		t.Errorf("opted in: %+v, %v", d, err)
	}
	o.shows(t, map[uuid.UUID]invocations.Askers{o.mine: invocations.AskersOwner, o.ours: invocations.AskersEveryone})
	inv, token := o.externalOf(t, o.mine)
	err = o.s.OptOut(key, o.mine)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := o.store.Invocation(t.Context(), inv.ID)
	if got.Outcome != invocations.OutcomeAgentUnreachable {
		t.Errorf("its open call is %q", got.Outcome)
	}
	if err := o.read(t, inv, token); !errors.Is(err, invocations.ErrHandleEnded) {
		t.Errorf("its handle: %v", err)
	}
	o.shows(t, map[uuid.UUID]invocations.Askers{o.mine: ""})
}

// Out again, as a retry after a failure, still ends what is open, and
// tells no one, as the runtime did not change.
func TestAnOptOutRepeatedStillEndsTheHandles(t *testing.T) {
	o := ownership(t)
	owner := as(t, o.person, false)
	_, err := o.s.OptIn(owner, o.mine, invocations.EnvelopeVersion, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := o.s.OptOut(owner, o.mine); err != nil {
		t.Fatal(err)
	}
	again, token := o.externalOf(t, o.mine)
	told := len(o.store.RuntimesChanged())
	if err := o.s.OptOut(owner, o.mine); err != nil {
		t.Errorf("out twice: %v", err)
	}
	if err := o.read(t, again, token); !errors.Is(err, invocations.ErrHandleEnded) {
		t.Errorf("a handle after the first opt-out: %v", err)
	}
	if got := o.store.RuntimesChanged(); len(got) != told {
		t.Errorf("out twice told %v; the runtime did not change", got[told:])
	}
}

// An opt-in and an opt-out each tell everyone signed in that the agent's
// runtime changed (agent_runtime.changed), so other people's badges and
// mention lists refetch; a refused opt-in tells no one.
func TestAnOptInOrOutTellsEveryoneTheRuntimeChanged(t *testing.T) {
	o := ownership(t)
	_, err := o.s.OptIn(as(t, o.other, false), o.mine, invocations.EnvelopeVersion, "")
	if !errors.Is(err, invocations.ErrNotFound) || len(o.store.RuntimesChanged()) != 0 {
		t.Fatalf("a refused opt-in: %v, told %v", err, o.store.RuntimesChanged())
	}
	_, err = o.s.OptIn(as(t, o.person, false), o.mine, invocations.EnvelopeVersion, "")
	if err != nil {
		t.Fatal(err)
	}
	err = o.s.OptOut(as(t, o.person, false), o.mine)
	if err != nil {
		t.Fatal(err)
	}
	got := o.store.RuntimesChanged()
	if !slices.Equal(got, []uuid.UUID{o.mine, o.mine}) {
		t.Errorf("told %v, want the agent twice", got)
	}
}

// shows checks the runtimes identity shows of the agents in askers, as the
// module derives them for it: askable with who may ask them, or not
// askable without.
func (o owned) shows(t *testing.T, askers map[uuid.UUID]invocations.Askers) {
	t.Helper()
	want := map[uuid.UUID]identity.Described{}
	for id, who := range askers {
		want[id] = identity.Described{Party: identity.PartyAgent, Runtime: identity.RuntimeExternal, Askable: who != "", Askers: string(who)}
	}
	got, err := o.s.DescribeServices(t.Context(), slices.Collect(maps.Keys(want)))
	for id := range got {
		if d := got[id]; d.Host != "" {
			d.Host = ""
			got[id] = d
		}
	}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("identity shows %v, %v; want %v", got, err, want)
	}
}

// externalOf opens an external call of agent with its handle.
func (o owned) externalOf(t *testing.T, agent uuid.UUID) (invocations.Invocation, string) {
	t.Helper()
	inv, _ := o.external(t)
	inv.ID, inv.AgentID = uuid.NewV7(), agent
	err := o.store.OpenInvocation(t.Context(), inv)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := o.s.Issue(t.Context(), inv)
	if err != nil {
		t.Fatal(err)
	}
	return inv, token
}

// The notice of an external agent is due on its first use and again once
// its host changed; it is not for an agent that is none, and a notice of
// a host it no longer sends to is refused.
func TestTheNoticeShowsOnFirstUseAndOnANewHost(t *testing.T) {
	o := ownership(t)
	_, err := o.s.OptIn(as(t, o.person, false), o.mine, invocations.EnvelopeVersion, "")
	if err != nil {
		t.Fatal(err)
	}
	asker := as(t, o.other, false)
	n, err := o.s.NoticeFor(asker, o.mine)
	if err != nil || !n.Due || n.Host != "agent.example" || n.Shown != "" {
		t.Errorf("first use: %+v, %v", n, err)
	}
	_, err = o.s.NoticeShown(asker, o.mine, "elsewhere.example")
	if !errors.Is(err, invocations.ErrConflict) {
		t.Errorf("a stale host: %v", err)
	}
	_, err = o.s.NoticeShown(asker, o.mine, "agent.example")
	if err != nil {
		t.Fatal(err)
	}
	n, err = o.s.NoticeFor(asker, o.mine)
	if err != nil || n.Due {
		t.Errorf("after it was shown: %+v, %v", n, err)
	}
	o.webhooks.Hosts[o.mine] = "new.example"
	n, err = o.s.NoticeFor(asker, o.mine)
	if err != nil || !n.Due || n.Shown != "agent.example" {
		t.Errorf("a new host: %+v, %v", n, err)
	}
	n, err = o.s.NoticeFor(asker, o.ours)
	if err != nil || n.Due || n.Host != "" {
		t.Errorf("an agent that is none: %+v, %v", n, err)
	}
	_, err = o.s.NoticeShown(asker, o.ours, "agent.example")
	if !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("shown for one that is none: %v", err)
	}
}

// An admin reads every invocation, newest first, a page at a time; a
// member does not. The owner reads their agent's, without other askers
// and without the ids of conversations they are not in, and not another
// agent's.
func TestTheLogIsAdminsAndTheOwnersAsTheyMaySee(t *testing.T) {
	o := ownership(t)
	elsewhere := uuid.NewV7()
	var logged []invocations.Invocation
	for i, c := range []struct{ agent, channel, asker uuid.UUID }{
		{o.mine, o.in, o.person}, {o.mine, elsewhere, o.other}, {o.ours, o.in, o.other},
	} {
		inv := invocations.Invocation{
			ID: uuid.NewV7(), AgentID: c.agent, AskerID: c.asker, ChannelID: c.channel, MessageID: uuid.NewV7(), ReplyID: uuid.NewV7(),
			Trigger: invocations.TriggerMention, Hops: 1, Grant: invocations.Grant{Reach: invocations.ReachMessage},
			Runtime: invocations.RuntimeExternal, CreatedAt: o.clock.now.Add(time.Duration(i) * time.Minute),
		}
		if err := o.store.OpenInvocation(t.Context(), inv); err != nil {
			t.Fatal(err)
		}
		logged = append(logged, inv)
	}
	_, err := o.s.AdminLog(as(t, o.person, false), uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, 0)
	if !errors.Is(err, invocations.ErrForbidden) {
		t.Errorf("a member reads the admins' log: %v", err)
	}
	admin := as(t, o.other, true)
	first, err := o.s.AdminLog(admin, uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, 2)
	if err != nil || len(first.Items) != 2 || first.Items[0].ID != logged[2].ID || first.Next != logged[1].ID {
		t.Fatalf("the first page %+v, %v", first, err)
	}
	rest, err := o.s.AdminLog(admin, uuid.UUID{}, uuid.UUID{}, first.Next, 2)
	if err != nil || len(rest.Items) != 1 || rest.Items[0].ID != logged[0].ID || rest.Next != (uuid.UUID{}) {
		t.Errorf("the next page %+v, %v", rest, err)
	}
	byAgent, err := o.s.AdminLog(admin, o.ours, uuid.UUID{}, uuid.UUID{}, 0)
	if err != nil || len(byAgent.Items) != 1 || byAgent.Items[0].ID != logged[2].ID {
		t.Errorf("one agent's %+v, %v", byAgent, err)
	}
	_, err = o.s.OwnerLog(as(t, o.person, false), o.ours, uuid.UUID{}, 0)
	if !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("an agent the caller does not own: %v", err)
	}
	// Only where the owner reads (docs/explanation/agents.md, "Who sees it"): the call
	// elsewhere is left out, not shown with its ids blanked.
	mine, err := o.s.OwnerLog(as(t, o.person, false), o.mine, uuid.UUID{}, 0)
	if err != nil || len(mine.Items) != 1 {
		t.Fatalf("the owner's %+v, %v", mine, err)
	}
	here := mine.Items[0]
	if here.ID != logged[0].ID || here.AskerID != o.person || here.ChannelID != o.in || here.MessageID != logged[0].MessageID {
		t.Errorf("where the owner is a member: %+v", here)
	}
	// One page of one is the call they read; its cursor leads past the
	// call elsewhere to the end.
	first, err = o.s.OwnerLog(as(t, o.person, false), o.mine, uuid.UUID{}, 1)
	if err != nil || len(first.Items) > 1 || len(first.Items) == 1 && first.Items[0].ID != logged[0].ID {
		t.Errorf("a page of one %+v, %v", first, err)
	}
	export, err := o.s.PersonalData(t.Context(), o.person)
	if err != nil || len(export.OfAgents) != 1 || export.OfAgents[0].ID != logged[0].ID {
		t.Errorf("the export of their agents' calls %+v, %v", export.OfAgents, err)
	}
}
