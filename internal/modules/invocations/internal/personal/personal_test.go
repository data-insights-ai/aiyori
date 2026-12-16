// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/personal"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

var now = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

const retention = 30 * 24 * time.Hour

// world is a person in every person column of the module, in a held
// conversation and a free one, beside another member, and the owner of
// an agent someone else asked.
type world struct {
	store                    *invocationstest.Store
	holds                    *invocationstest.Holds
	erasures                 *invocationstest.Erasures
	part                     module.Personal
	person, other, owner     uuid.UUID
	agent, owned, held, free uuid.UUID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		store: invocationstest.NewStore(), holds: &invocationstest.Holds{}, erasures: &invocationstest.Erasures{},
		person: uuid.NewV7(), other: uuid.NewV7(), owner: uuid.NewV7(),
		agent: uuid.NewV7(), owned: uuid.NewV7(), held: uuid.NewV7(), free: uuid.NewV7(),
	}
	w.holds.Scope.Channels = []uuid.UUID{w.held}
	service := invocations.NewService(invocations.Ports{
		Store: w.store, Holds: w.holds.Held, Owners: invocationstest.Owners{w.owner: {w.owned}},
		Members: invocationstest.Members{w.held: {w.owner}}, Erasures: w.erasures,
		Now: func() time.Time { return now },
	})
	w.part = personal.Part(service, retention)
	ctx := t.Context()
	steps := []error{}
	for i, ch := range []uuid.UUID{w.held, w.free} {
		at := now.Add(-time.Duration(i+1) * time.Hour)
		steps = append(steps,
			w.store.OpenInvocation(ctx, ask(w.agent, w.person, ch, at)),
			w.store.SetPolicy(ctx, invocations.Policy{
				ChannelID: ch, AgentID: w.agent, Grant: invocations.Grant{Reach: invocations.ReachThread, Documents: true}, SetBy: w.person, SetAt: at,
			}),
			w.store.SayYes(ctx, invocations.Consent{ChannelID: ch, AgentID: w.agent, MemberID: w.person, SaidAt: at}),
			w.store.SayYes(ctx, invocations.Consent{ChannelID: ch, AgentID: w.agent, MemberID: w.other, SaidAt: at}),
			w.store.SwitchOff(ctx, invocations.Switch{ChannelID: ch, OffBy: w.person, OffAt: at}),
		)
	}
	steps = append(steps,
		w.store.OpenInvocation(ctx, ask(w.owned, w.other, w.free, now)),
		w.store.OpenInvocation(ctx, ask(w.owned, w.owner, w.free, now)),
		w.store.ShowNotice(ctx, invocations.Notice{PersonID: w.person, AgentID: w.agent, Host: "agent.example", ShownAt: now}),
		w.store.OptIn(ctx, invocations.Envelope{AgentID: w.agent, Version: 1, OptedInBy: w.person, OptedInAt: now}),
	)
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func ask(agent, asker, channel uuid.UUID, at time.Time) invocations.Invocation {
	return invocations.Invocation{
		ID: uuid.NewV7(), AgentID: agent, AskerID: asker, ChannelID: channel, MessageID: uuid.NewV7(),
		Trigger: invocations.TriggerMention, Grant: invocations.Grant{Reach: invocations.ReachMessage},
		Runtime: invocations.RuntimeExternal, Host: "agent.example", CreatedAt: at,
	}
}

func (w *world) export(t *testing.T, person uuid.UUID) api.PersonalDataExport {
	t.Helper()
	return moduletest.Export(t, invocations.ModuleName, w.part, person)
}

func (w *world) erase(t *testing.T, person uuid.UUID) {
	t.Helper()
	err := w.part.Erase(t.Context(), module.Erasure{Person: person})
	if err != nil {
		t.Fatal(err)
	}
}

func id(p *types.UUID) uuid.UUID {
	if p == nil {
		return uuid.UUID{}
	}
	return uuid.UUID(*p)
}

// The export holds every person column as the fragment describes it.
func TestTheExportHoldsEveryPersonColumn(t *testing.T) {
	w := newWorld(t)
	got := w.export(t, w.person)
	if len(got.AgentInvocations) != 2 || id(got.AgentInvocations[0].AskerId) != w.person || got.AgentInvocations[0].Outcome != nil {
		t.Errorf("asked %+v", got.AgentInvocations)
	}
	if len(got.AgentConsents) != 2 || got.AgentConsents[0].ErasedAt != nil {
		t.Errorf("consents %+v", got.AgentConsents)
	}
	if len(got.AgentPolicies) != 2 || got.AgentPolicies[0].Grant != api.InvocationGrantThread || !got.AgentPolicies[0].Documents {
		t.Errorf("policies %+v", got.AgentPolicies)
	}
	if len(got.AgentSwitches) != 2 {
		t.Errorf("switches %+v", got.AgentSwitches)
	}
	if len(got.AgentNotices) != 1 || got.AgentNotices[0].Host != "agent.example" {
		t.Errorf("notices %+v", got.AgentNotices)
	}
	if len(got.AgentEnvelopeOptIns) != 1 || got.AgentEnvelopeOptIns[0].Version != 1 {
		t.Errorf("opt-ins %+v", got.AgentEnvelopeOptIns)
	}
	if len(got.OwnedAgentInvocations) != 0 {
		t.Errorf("a person who owns no agent: %+v", got.OwnedAgentInvocations)
	}
}

// The owner's export holds their agent's invocations, without who else
// asked; their own asks keep their id.
func TestTheOwnersExportLeavesOtherAskersOut(t *testing.T) {
	w := newWorld(t)
	got := w.export(t, w.owner)
	of := got.OwnedAgentInvocations
	if len(of) != 2 {
		t.Fatalf("owned %+v", of)
	}
	for _, i := range of {
		if asker := id(i.AskerId); asker != (uuid.UUID{}) && asker != w.owner {
			t.Errorf("names another asker: %+v", i)
		}
	}
	if id(of[0].AskerId) == id(of[1].AskerId) {
		t.Errorf("the owner's own ask lost their id: %+v", of)
	}
}

// Erasing the person keeps what the held conversation keeps for the hold
// and removes or forgets everything else, column by column.
func TestTheErasureKeepsTheHeldConversation(t *testing.T) {
	w := newWorld(t)
	w.erase(t, w.person)
	got := w.export(t, w.person)
	if len(got.AgentInvocations) != 1 || id(got.AgentInvocations[0].ChannelId) != w.held {
		t.Errorf("only the held invocation names the asker: %+v", got.AgentInvocations)
	}
	kept := got.AgentConsents
	if len(kept) != 1 || kept[0].ChannelId != types.UUID(w.held) || kept[0].ErasedAt == nil || !kept[0].ErasedAt.Equal(now) {
		t.Errorf("the held yes is kept marked erased, the other deleted: %+v", kept)
	}
	if len(got.AgentPolicies) != 1 || got.AgentPolicies[0].ChannelId != types.UUID(w.held) {
		t.Errorf("policies %+v", got.AgentPolicies)
	}
	if len(got.AgentSwitches) != 1 || got.AgentSwitches[0].ChannelId != types.UUID(w.held) {
		t.Errorf("switches %+v", got.AgentSwitches)
	}
	if len(got.AgentNotices) != 0 || len(got.AgentEnvelopeOptIns) != 0 {
		t.Errorf("notices %+v, opt-ins %+v", got.AgentNotices, got.AgentEnvelopeOptIns)
	}
	forgotten, err := w.store.AskedBy(t.Context(), invocations.Nobody)
	if err != nil || len(forgotten) != 1 || forgotten[0].ChannelID != w.free || forgotten[0].AgentID != w.agent {
		t.Errorf("the free invocation names nobody and keeps the rest: %+v, %v", forgotten, err)
	}
	policies, err := w.store.PoliciesSetBy(t.Context(), invocations.Nobody)
	if err != nil || len(policies) != 1 || policies[0].ChannelID != w.free {
		t.Errorf("the free policy stays the channel's: %+v, %v", policies, err)
	}
	switches, err := w.store.SwitchesOffBy(t.Context(), invocations.Nobody)
	if err != nil || len(switches) != 1 || switches[0].ChannelID != w.free {
		t.Errorf("the free switch stays off: %+v, %v", switches, err)
	}
	envelopes, err := w.store.EnvelopesOptedInBy(t.Context(), invocations.Nobody)
	if err != nil || len(envelopes) != 1 || envelopes[0].AgentID != w.agent {
		t.Errorf("the opt-in stays the agent's: %+v, %v", envelopes, err)
	}
	others := w.export(t, w.other)
	if len(others.AgentConsents) != 2 || others.AgentConsents[0].ErasedAt != nil {
		t.Errorf("another member's yeses: %+v", others.AgentConsents)
	}
}

// A consent kept for a hold is no yes; without a hold, nothing of the
// person is left.
func TestAConsentKeptForAHoldIsNoYes(t *testing.T) {
	w := newWorld(t)
	w.erase(t, w.person)
	consents, err := w.store.ConsentsOf(t.Context(), w.person)
	if err != nil || len(consents) != 1 || consents[0].Counts() {
		t.Fatalf("kept %+v, %v", consents, err)
	}
	w.holds.Scope = records.HeldScope{}
	w.erase(t, w.person)
	got := w.export(t, w.person)
	if len(got.AgentInvocations)+len(got.AgentConsents)+len(got.AgentPolicies)+len(got.AgentSwitches) != 0 {
		t.Errorf("after the hold's release %+v", got)
	}
}

// The sweep forgets the askers past the retention, outside held
// conversations, and counts them.
func TestTheRetentionForgetsAskersOutsideHolds(t *testing.T) {
	w := newWorld(t)
	old := now.Add(-2 * retention)
	for _, ch := range []uuid.UUID{w.held, w.free} {
		err := w.store.OpenInvocation(t.Context(), ask(w.agent, w.other, ch, old))
		if err != nil {
			t.Fatal(err)
		}
	}
	removed, err := w.part.Retain(t.Context(), module.Retention{Now: now})
	if err != nil || removed["invocationAskers"] != 1 {
		t.Fatalf("removed %v, %v", removed, err)
	}
	asked, err := w.store.AskedBy(t.Context(), w.other)
	if err != nil || len(asked) != 2 {
		t.Errorf("the held and the owned invocation keep the asker: %+v, %v", asked, err)
	}
}

// Without chat's holds the module cannot tell what a hold keeps, so it
// removes nothing.
func TestWithoutHoldsNothingIsErased(t *testing.T) {
	store := invocationstest.NewStore()
	part := personal.Part(invocations.NewService(invocations.Ports{Store: store, Owners: invocationstest.Owners{}}), retention)
	err := part.Erase(t.Context(), module.Erasure{Person: uuid.NewV7()})
	if err == nil {
		t.Error("erased without holds")
	}
	_, err = part.Retain(t.Context(), module.Retention{Now: now})
	if err == nil {
		t.Error("swept without holds")
	}
}

// A hold that names the person as custodian keeps their invocations,
// policies and switches wherever they are, and their yeses marked erased;
// the sweep passes over their invocations too (ADR 0023).
func TestAHoldKeepsACustodiansRows(t *testing.T) {
	w := newWorld(t)
	w.holds.Scope = records.HeldScope{Custodians: []uuid.UUID{w.person}}
	err := w.store.OpenInvocation(t.Context(), ask(w.agent, w.person, w.free, now.Add(-2*retention)))
	if err != nil {
		t.Fatal(err)
	}
	removed, err := w.part.Retain(t.Context(), module.Retention{Now: now})
	if err != nil || removed["invocationAskers"] != 0 {
		t.Errorf("swept %v, %v", removed, err)
	}
	w.erase(t, w.person)
	got := w.export(t, w.person)
	if len(got.AgentInvocations) != 3 || len(got.AgentPolicies) != 2 || len(got.AgentSwitches) != 2 {
		t.Errorf("kept %d invocations, %d policies, %d switches", len(got.AgentInvocations), len(got.AgentPolicies), len(got.AgentSwitches))
	}
	if len(got.AgentConsents) != 2 || got.AgentConsents[0].ErasedAt == nil || got.AgentConsents[1].ErasedAt == nil {
		t.Errorf("consents %+v", got.AgentConsents)
	}
}

// An owner sees their agent's invocations only in conversations they
// read (ADR 0040): elsewhere their export names no channel, message or
// reply, only when, how and how it ended.
func TestTheOwnersExportNamesOnlyConversationsTheyRead(t *testing.T) {
	w := newWorld(t)
	err := w.store.OpenInvocation(t.Context(), ask(w.owned, w.other, w.held, now))
	if err != nil {
		t.Fatal(err)
	}
	got := w.export(t, w.owner)
	of := got.OwnedAgentInvocations
	if len(of) != 3 {
		t.Fatalf("owned %+v", of)
	}
	for _, i := range of {
		inside := i.ChannelId != nil && *i.ChannelId == types.UUID(w.held)
		if !inside && (i.ChannelId != nil || i.MessageId != nil || i.ReplyId != nil) {
			t.Errorf("names a conversation the owner does not read: %+v", i)
		}
		if i.Trigger != api.ExportedInvocationTriggerMention || i.CreatedAt.IsZero() {
			t.Errorf("lost what the owner may see: %+v", i)
		}
	}
	if !slices.ContainsFunc(of, func(i api.ExportedInvocation) bool { return i.ChannelId != nil && i.MessageId != nil }) {
		t.Errorf("the conversation the owner reads lost its ids: %+v", of)
	}
	asked := w.export(t, w.other)
	if len(asked.AgentInvocations) != 2 || slices.ContainsFunc(asked.AgentInvocations, func(i api.ExportedInvocation) bool { return i.ChannelId == nil }) {
		t.Errorf("the asker's own export keeps the conversation: %+v", asked.AgentInvocations)
	}
}

// retain runs the retention sweep and fails the test on an error.
func (w *world) retain(t *testing.T) {
	t.Helper()
	_, err := w.part.Retain(t.Context(), module.Retention{Now: now})
	if err != nil {
		t.Fatal(err)
	}
}

// What a hold kept of a person erased meanwhile stays while it holds and
// goes at the first retention sweep after its release, column by column:
// the asker, the yes kept marked erased, the policy's setter and the
// switch's; another member keeps theirs.
func TestTheRetentionForgetsWhatAReleasedHoldKeptOfTheErased(t *testing.T) {
	w := newWorld(t)
	w.erase(t, w.person)
	w.erasures.Erased = []uuid.UUID{w.person}
	w.retain(t)
	held := w.export(t, w.person)
	if len(held.AgentInvocations) != 1 || len(held.AgentConsents) != 1 || len(held.AgentPolicies) != 1 || len(held.AgentSwitches) != 1 {
		t.Fatalf("under the hold the sweep kept %+v", held)
	}

	w.holds.Scope = records.HeldScope{}
	w.retain(t)
	got := w.export(t, w.person)
	if len(got.AgentInvocations) != 0 {
		t.Errorf("the invocation still names the erased asker: %+v", got.AgentInvocations)
	}
	if len(got.AgentConsents) != 0 {
		t.Errorf("the yes kept marked erased stays: %+v", got.AgentConsents)
	}
	if len(got.AgentPolicies) != 0 {
		t.Errorf("the policy still names its erased setter: %+v", got.AgentPolicies)
	}
	if len(got.AgentSwitches) != 0 {
		t.Errorf("the switch still names who turned it off: %+v", got.AgentSwitches)
	}
	others := w.export(t, w.other)
	if len(others.AgentConsents) != 2 || len(others.AgentInvocations) != 1 {
		t.Errorf("a living member lost theirs: %+v", others)
	}
}

// A demo instance deletes an erased visitor's account for good: its sweep
// also finds the ids identity no longer knows, but not a living person's;
// elsewhere it reads identity's list alone.
func TestADemoSweepForgetsTheVisitorsIdentityDeleted(t *testing.T) {
	for _, demo := range []bool{false, true} {
		store := invocationstest.NewStore()
		visitor, ada, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
		for _, asker := range []uuid.UUID{visitor, ada} {
			err := store.OpenInvocation(t.Context(), ask(uuid.NewV7(), asker, channel, now))
			if err != nil {
				t.Fatal(err)
			}
		}
		erasures := &invocationstest.Erasures{Known: []identity.User{{ID: ada, Kind: identity.KindPerson, Email: "ada@example.org"}}}
		service := invocations.NewService(invocations.Ports{
			Store: store, Holds: (&invocationstest.Holds{}).Held, Owners: invocationstest.Owners{}, Erasures: erasures, Demo: demo, ErasedPage: 1,
		})
		_, err := personal.Part(service, retention).Retain(t.Context(), module.Retention{Now: now})
		if err != nil {
			t.Fatal(err)
		}
		visitors, err := store.AskedBy(t.Context(), visitor)
		if err != nil || len(visitors) != map[bool]int{false: 1, true: 0}[demo] {
			t.Errorf("demo %v: the visitor's invocations %+v, %v", demo, visitors, err)
		}
		adas, err := store.AskedBy(t.Context(), ada)
		if err != nil || len(adas) != 1 {
			t.Errorf("demo %v: a living person's invocations %+v, %v", demo, adas, err)
		}
	}
}

// Without identity's answer on erased accounts the sweep fails rather
// than keep what a released hold kept unnoticed.
func TestTheSweepRefusesWithoutIdentity(t *testing.T) {
	part := personal.Part(invocations.NewService(invocations.Ports{
		Store: invocationstest.NewStore(), Holds: (&invocationstest.Holds{}).Held, Owners: invocationstest.Owners{},
	}), retention)
	_, err := part.Retain(t.Context(), module.Retention{Now: now})
	if !errors.Is(err, identity.ErrNoErasures) {
		t.Errorf("swept without identity: %v", err)
	}
}
