// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// StoreContract is what every invocations.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) Seeded) {
	t.Run("an invocation reads back as written", func(t *testing.T) { roundTrip(t, open(t)) })
	t.Run("the person columns read back by person", func(t *testing.T) { byPerson(t, open(t)) })
	t.Run("a second row of one key is refused", func(t *testing.T) { duplicates(t, open(t)) })
	t.Run("forgetting keeps held conversations", func(t *testing.T) { forgetting(t, open(t)) })
	t.Run("forgetting keeps a custodian's rows", func(t *testing.T) { custodian(t, open(t)) })
	t.Run("a released hold lets several people go at once", func(t *testing.T) { releasing(t, open(t)) })
	t.Run("the people the held columns name read back by id", func(t *testing.T) { naming(t, open(t)) })
	t.Run("the sweep forgets in batches outside holds", func(t *testing.T) { sweeping(t, open(t)) })
	t.Run("an invocation closes once and its open hops read back", func(t *testing.T) { closing(t, open(t)) })
	t.Run("an agent's open invocations close together", func(t *testing.T) { retiring(t, open(t)) })
	t.Run("a handle reads back by its hash, one per invocation", func(t *testing.T) { issuing(t, open(t)) })
	t.Run("an event ends the open handles of its scope", func(t *testing.T) { ending(t, open(t)) })
	t.Run("chat reads the open calls without membership and closes them by reply", func(t *testing.T) { chatting(t, open(t)) })
	t.Run("a conversation's rules read back", func(t *testing.T) { rules(t, open(t)) })
	t.Run("an envelope's invocation and handle read back", func(t *testing.T) { enveloping(t, open(t)) })
	t.Run("lapsed and unreachable calls close", func(t *testing.T) { lapsing(t, open(t)) })
	t.Run("a step's calls read back, are answered once and lapse", func(t *testing.T) { stepping(t, open(t)) })
	t.Run("the operations' writes are idempotent and read back", func(t *testing.T) { operating(t, open(t)) })
	t.Run("the log reads newest first by page, agent and conversation", func(t *testing.T) { logging(t, open(t)) })
	t.Run("the busiest askers and conversations count what the caps count", func(t *testing.T) { counting(t, open(t)) })
	t.Run("a failed transaction keeps nothing", func(t *testing.T) { rollback(t, open(t)) })
	t.Run("a change's event is written only in its transaction", func(t *testing.T) { telling(t, open(t)) })
}

// at is a time the database keeps exactly: microseconds, UTC.
func at(minute int) time.Time { return time.Date(2026, 12, 1, 9, minute, 0, 0, time.UTC) }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// invocation is an open mention of agent by asker in channel at minute.
func invocation(agent, asker, channel uuid.UUID, minute int) invocations.Invocation {
	return invocations.Invocation{
		ID: uuid.NewV7(), AgentID: agent, AskerID: asker, ChannelID: channel, MessageID: uuid.NewV7(),
		Trigger: invocations.TriggerMention, Grant: invocations.Grant{Reach: invocations.ReachMessage},
		Runtime: invocations.RuntimeExternal, Host: "agent.example", CreatedAt: at(minute),
	}
}

func roundTrip(t *testing.T, s Seeded) {
	ctx := t.Context()
	cost := 0.125
	closed := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: uuid.NewV7(), AskerID: uuid.NewV7(), ChannelID: uuid.NewV7(),
		MessageID: uuid.NewV7(), ReplyID: uuid.NewV7(), Trigger: invocations.TriggerEventRule, Hops: 2,
		Grant:   invocations.Grant{Reach: invocations.ReachThread, Documents: true},
		Runtime: invocations.RuntimeHosted, Outcome: invocations.OutcomeAnswered, Cost: &cost,
		CreatedAt: at(1), ClosedAt: at(2),
	}
	must(t, s.OpenInvocation(ctx, closed))
	open := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: closed.AgentID, AskerID: closed.AskerID, ChannelID: closed.ChannelID,
		Trigger: invocations.TriggerMembership, Grant: invocations.Grant{Reach: invocations.ReachIDs},
		Runtime: invocations.RuntimeNone, CreatedAt: at(3),
	}
	must(t, s.OpenInvocation(ctx, open))
	got, err := s.AskedBy(ctx, closed.AskerID)
	if err != nil || len(got) != 2 {
		t.Fatalf("asked %+v, %v", got, err)
	}
	if g := got[0]; g.Cost == nil || *g.Cost != cost || g.ReplyID != closed.ReplyID || g.Hops != 2 ||
		g.Grant != closed.Grant || g.Outcome != closed.Outcome || !g.ClosedAt.Equal(at(2)) || g.Trigger != closed.Trigger {
		t.Errorf("the closed invocation reads %+v, wrote %+v", g, closed)
	}
	if g := got[1]; g.Cost != nil || g.MessageID != (uuid.UUID{}) || g.Outcome != "" || !g.ClosedAt.IsZero() || g.Runtime != invocations.RuntimeNone {
		t.Errorf("the open invocation reads %+v", g)
	}
	of, err := s.InvocationsOf(ctx, []uuid.UUID{closed.AgentID, uuid.NewV7()})
	if err != nil || len(of) != 2 || of[0].ID != closed.ID {
		t.Errorf("of the agent %+v, %v", of, err)
	}
}

// seeded is one person in every person column, in a channel held and one
// not, and someone else beside them.
type seeded struct {
	person, other, agent, held, free uuid.UUID
}

func seed(t *testing.T, s Seeded) seeded {
	ctx := t.Context()
	d := seeded{person: uuid.NewV7(), other: uuid.NewV7(), agent: uuid.NewV7(), held: uuid.NewV7(), free: uuid.NewV7()}
	for i, ch := range []uuid.UUID{d.held, d.free} {
		must(t, s.OpenInvocation(ctx, invocation(d.agent, d.person, ch, i)))
		must(t, s.OpenInvocation(ctx, invocation(d.agent, d.other, ch, 10+i)))
		policy := invocations.Policy{ChannelID: ch, AgentID: d.agent, Grant: invocations.Grant{Reach: invocations.ReachConversation}, SetBy: d.person, SetAt: at(i)}
		must(t, s.SetPolicy(ctx, policy))
		must(t, s.SayYes(ctx, invocations.Consent{ChannelID: ch, AgentID: d.agent, MemberID: d.person, SaidAt: at(i)}))
		must(t, s.SayYes(ctx, invocations.Consent{ChannelID: ch, AgentID: d.agent, MemberID: d.other, SaidAt: at(i)}))
		must(t, s.SwitchOff(ctx, invocations.Switch{ChannelID: ch, OffBy: d.person, OffAt: at(i)}))
	}
	must(t, s.ShowNotice(ctx, invocations.Notice{PersonID: d.person, AgentID: d.agent, Host: "agent.example", ShownAt: at(1)}))
	must(t, s.ShowNotice(ctx, invocations.Notice{PersonID: d.other, AgentID: d.agent, Host: "agent.example", ShownAt: at(1)}))
	must(t, s.OptIn(ctx, invocations.Envelope{AgentID: d.agent, Version: 1, OptedInBy: d.person, OptedInAt: at(1)}))
	return d
}

func byPerson(t *testing.T, s Seeded) {
	ctx := t.Context()
	d := seed(t, s)
	asked, err := s.AskedBy(ctx, d.person)
	if err != nil || len(asked) != 2 || asked[0].ChannelID != d.held {
		t.Errorf("asked %+v, %v", asked, err)
	}
	consents, err := s.ConsentsOf(ctx, d.person)
	if err != nil || len(consents) != 2 || !consents[0].Counts() {
		t.Errorf("consents %+v, %v", consents, err)
	}
	policies, err := s.PoliciesSetBy(ctx, d.person)
	if err != nil || len(policies) != 2 || policies[0].Grant.Reach != invocations.ReachConversation {
		t.Errorf("policies %+v, %v", policies, err)
	}
	switches, err := s.SwitchesOffBy(ctx, d.person)
	if err != nil || len(switches) != 2 {
		t.Errorf("switches %+v, %v", switches, err)
	}
	notices, err := s.NoticesOf(ctx, d.person)
	if err != nil || len(notices) != 1 || notices[0].Host != "agent.example" {
		t.Errorf("notices %+v, %v", notices, err)
	}
	envelopes, err := s.EnvelopesOptedInBy(ctx, d.person)
	if err != nil || len(envelopes) != 1 || envelopes[0].Version != 1 {
		t.Errorf("envelopes %+v, %v", envelopes, err)
	}
	none, err := s.ConsentsOf(ctx, uuid.NewV7())
	if err != nil || none == nil || len(none) != 0 {
		t.Errorf("a stranger's consents %#v, %v", none, err)
	}
}

func duplicates(t *testing.T, s Seeded) {
	ctx := t.Context()
	d := seed(t, s)
	refused := map[string]error{
		"policy": s.SetPolicy(ctx, invocations.Policy{
			ChannelID: d.free, AgentID: d.agent, Grant: invocations.Grant{Reach: invocations.ReachIDs}, SetBy: d.other, SetAt: at(5),
		}),
		"consent":  s.SayYes(ctx, invocations.Consent{ChannelID: d.free, AgentID: d.agent, MemberID: d.person, SaidAt: at(5)}),
		"switch":   s.SwitchOff(ctx, invocations.Switch{ChannelID: d.free, OffBy: d.other, OffAt: at(5)}),
		"notice":   s.ShowNotice(ctx, invocations.Notice{PersonID: d.person, AgentID: d.agent, Host: "other.example", ShownAt: at(5)}),
		"envelope": s.OptIn(ctx, invocations.Envelope{AgentID: d.agent, Version: 2, OptedInBy: d.other, OptedInAt: at(5)}),
	}
	for what, err := range refused {
		if err == nil {
			t.Errorf("a second %s was kept", what)
		}
	}
}

func forgetting(t *testing.T, s Seeded) {
	ctx := t.Context()
	d := seed(t, s)
	held := records.HeldScope{Channels: []uuid.UUID{d.held}, Custodians: []uuid.UUID{}}
	err := s.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
		return errors.Join(
			tx.LockHolds(ctx),
			tx.ForgetAskers(ctx, []uuid.UUID{d.person}, held),
			tx.ForgetPolicySetters(ctx, []uuid.UUID{d.person}, held),
			tx.ForgetSwitchers(ctx, []uuid.UUID{d.person}, held),
			tx.EraseConsents(ctx, []uuid.UUID{d.person}, held, at(30)),
			tx.ForgetOptIns(ctx, d.person),
			tx.DeleteNotices(ctx, d.person),
		)
	})
	must(t, err)
	asked, err := s.AskedBy(ctx, d.person)
	if err != nil || len(asked) != 1 || asked[0].ChannelID != d.held {
		t.Errorf("the held conversation keeps the asker, the other not: %+v, %v", asked, err)
	}
	forgotten, err := s.AskedBy(ctx, invocations.Nobody)
	if err != nil || len(forgotten) != 1 || forgotten[0].ChannelID != d.free || forgotten[0].AgentID != d.agent {
		t.Errorf("the forgotten invocation keeps the rest: %+v, %v", forgotten, err)
	}
	consents, err := s.ConsentsOf(ctx, d.person)
	if err != nil || len(consents) != 1 || consents[0].ChannelID != d.held || consents[0].Counts() || !consents[0].ErasedAt.Equal(at(30)) {
		t.Errorf("the held consent stays marked erased, the other goes: %+v, %v", consents, err)
	}
	others, err := s.ConsentsOf(ctx, d.other)
	if err != nil || len(others) != 2 || !others[0].Counts() || !others[1].Counts() {
		t.Errorf("another member's yeses: %+v, %v", others, err)
	}
	policies, err := s.PoliciesSetBy(ctx, d.person)
	if err != nil || len(policies) != 1 || policies[0].ChannelID != d.held {
		t.Errorf("policies %+v, %v", policies, err)
	}
	switches, err := s.SwitchesOffBy(ctx, d.person)
	if err != nil || len(switches) != 1 || switches[0].ChannelID != d.held {
		t.Errorf("switches %+v, %v", switches, err)
	}
	notices, err := s.NoticesOf(ctx, d.person)
	if err != nil || len(notices) != 0 {
		t.Errorf("notices %+v, %v", notices, err)
	}
	kept, err := s.NoticesOf(ctx, d.other)
	if err != nil || len(kept) != 1 {
		t.Errorf("another's notices %+v, %v", kept, err)
	}
	envelopes, err := s.EnvelopesOptedInBy(ctx, invocations.Nobody)
	if err != nil || len(envelopes) != 1 || envelopes[0].AgentID != d.agent {
		t.Errorf("the opt-in stays the agent's: %+v, %v", envelopes, err)
	}
	again := s.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
		return tx.EraseConsents(ctx, []uuid.UUID{d.person}, held, at(40))
	})
	must(t, again)
	consents, err = s.ConsentsOf(ctx, d.person)
	if err != nil || len(consents) != 1 || !consents[0].ErasedAt.Equal(at(30)) {
		t.Errorf("a second erasure moves the mark: %+v, %v", consents, err)
	}
}

func sweeping(t *testing.T, s Seeded) {
	ctx := t.Context()
	asker, custodian, agent, held, free := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for minute := range 3 {
		must(t, s.OpenInvocation(ctx, invocation(agent, asker, free, minute)))
	}
	must(t, s.OpenInvocation(ctx, invocation(agent, asker, held, 0)))
	must(t, s.OpenInvocation(ctx, invocation(agent, custodian, free, 0)))
	must(t, s.OpenInvocation(ctx, invocation(agent, asker, free, 20)))
	sweep := func(limit int) int {
		t.Helper()
		var n int
		err := s.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
			var err error
			n, err = tx.ForgetAskersBefore(ctx, at(10), records.HeldScope{Channels: []uuid.UUID{held}, Custodians: []uuid.UUID{custodian}}, limit)
			return err
		})
		must(t, err)
		return n
	}
	first := sweep(2)
	second := sweep(2)
	third := sweep(2)
	if first != 2 || second != 1 || third != 0 {
		t.Errorf("batches %d, %d, %d", first, second, third)
	}
	asked, err := s.AskedBy(ctx, asker)
	if err != nil || len(asked) != 2 || !slices.ContainsFunc(asked, func(i invocations.Invocation) bool { return i.ChannelID == held }) {
		t.Errorf("the held and the recent invocation keep the asker: %+v, %v", asked, err)
	}
	kept, err := s.AskedBy(ctx, custodian)
	if err != nil || len(kept) != 1 {
		t.Errorf("a custodian's invocation keeps its asker: %+v, %v", kept, err)
	}
}

func rollback(t *testing.T, s Seeded) {
	ctx := t.Context()
	failed := errors.New("failed")
	asker := uuid.NewV7()
	err := s.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
		must(t, tx.OpenInvocation(ctx, invocation(uuid.NewV7(), asker, uuid.NewV7(), 1)))
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("the transaction: %v", err)
	}
	asked, err := s.AskedBy(ctx, asker)
	if err != nil || len(asked) != 0 {
		t.Errorf("kept %+v, %v", asked, err)
	}
}

// custodian keeps, for a hold that names the person, their invocations,
// policies and switches everywhere, and their yeses marked erased.
func custodian(t *testing.T, s Seeded) {
	ctx := t.Context()
	d := seed(t, s)
	held := records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{d.person}}
	err := s.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
		return errors.Join(
			tx.LockHolds(ctx),
			tx.ForgetAskers(ctx, []uuid.UUID{d.person}, held),
			tx.ForgetPolicySetters(ctx, []uuid.UUID{d.person}, held),
			tx.ForgetSwitchers(ctx, []uuid.UUID{d.person}, held),
			tx.EraseConsents(ctx, []uuid.UUID{d.person}, held, at(30)),
		)
	})
	must(t, err)
	asked, err := s.AskedBy(ctx, d.person)
	if err != nil || len(asked) != 2 {
		t.Errorf("asked %+v, %v", asked, err)
	}
	consents, err := s.ConsentsOf(ctx, d.person)
	if err != nil || len(consents) != 2 || consents[0].Counts() || consents[1].Counts() {
		t.Errorf("consents %+v, %v", consents, err)
	}
	policies, err := s.PoliciesSetBy(ctx, d.person)
	if err != nil || len(policies) != 2 {
		t.Errorf("policies %+v, %v", policies, err)
	}
	switches, err := s.SwitchesOffBy(ctx, d.person)
	if err != nil || len(switches) != 2 {
		t.Errorf("switches %+v, %v", switches, err)
	}
}

// releasing forgets, once the hold is released, what it kept of two
// erased people at once: their invocations, policies and switches name
// nobody and their yeses go, the one marked erased too.
func releasing(t *testing.T, s Seeded) {
	ctx := t.Context()
	d := seed(t, s)
	forget := func(held records.HeldScope, people ...uuid.UUID) {
		t.Helper()
		err := s.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
			return errors.Join(
				tx.LockHolds(ctx),
				tx.ForgetAskers(ctx, people, held),
				tx.ForgetPolicySetters(ctx, people, held),
				tx.ForgetSwitchers(ctx, people, held),
				tx.EraseConsents(ctx, people, held, at(30)),
			)
		})
		must(t, err)
	}
	forget(records.HeldScope{Channels: []uuid.UUID{d.held}, Custodians: []uuid.UUID{}}, d.person)
	forget(records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}, d.person, d.other)
	for _, person := range []uuid.UUID{d.person, d.other} {
		asked, err := s.AskedBy(ctx, person)
		if err != nil || len(asked) != 0 {
			t.Errorf("asked %+v, %v", asked, err)
		}
		consents, err := s.ConsentsOf(ctx, person)
		if err != nil || len(consents) != 0 {
			t.Errorf("consents %+v, %v", consents, err)
		}
	}
	policies, err := s.PoliciesSetBy(ctx, d.person)
	if err != nil || len(policies) != 0 {
		t.Errorf("policies %+v, %v", policies, err)
	}
	switches, err := s.SwitchesOffBy(ctx, d.person)
	if err != nil || len(switches) != 0 {
		t.Errorf("switches %+v, %v", switches, err)
	}
	forgotten, err := s.AskedBy(ctx, invocations.Nobody)
	if err != nil || len(forgotten) != 4 {
		t.Errorf("the invocations stay, naming nobody: %+v, %v", forgotten, err)
	}
}

// naming lists the people the asker, yes, policy and switch columns name,
// by id after the cursor a page at a time, never Nobody.
func naming(t *testing.T, s Seeded) {
	ctx := t.Context()
	d := seed(t, s)
	setter, switcher := uuid.NewV7(), uuid.NewV7()
	policy := invocations.Policy{ChannelID: uuid.NewV7(), AgentID: d.agent, Grant: invocations.Grant{Reach: invocations.ReachIDs}, SetBy: setter, SetAt: at(1)}
	must(t, s.SetPolicy(ctx, policy))
	must(t, s.SwitchOff(ctx, invocations.Switch{ChannelID: uuid.NewV7(), OffBy: switcher, OffAt: at(1)}))
	must(t, s.OpenInvocation(ctx, invocation(d.agent, invocations.Nobody, d.free, 5)))
	want := []uuid.UUID{d.person, d.other, setter, switcher}
	slices.SortFunc(want, uuid.UUID.Compare)

	first, err := s.NamedPeople(ctx, uuid.UUID{}, 3)
	if err != nil || !slices.Equal(first, want[:3]) {
		t.Fatalf("the first page %v, %v; want %v", first, err, want[:3])
	}
	rest, err := s.NamedPeople(ctx, first[len(first)-1], 3)
	if err != nil || !slices.Equal(rest, want[3:]) {
		t.Errorf("the rest %v, %v; want %v", rest, err, want[3:])
	}
}
