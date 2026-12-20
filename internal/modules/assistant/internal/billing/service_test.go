// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// channels is a billing.Channels: the channels that exist, and who owns them.
type channels struct {
	kinds  map[uuid.UUID]chat.Kind
	owners map[uuid.UUID]uuid.UUID
}

func (c channels) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	kind, ok := c.kinds[id]
	if !ok {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	p, _ := identity.PrincipalFrom(ctx)
	if kind == chat.KindPrivate && !p.ActsAsAdmin() {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	v := chat.ChannelView{ID: id, Kind: kind}
	if c.owners[id] == p.UserID {
		v.Role = chat.RoleOwner
	}
	return v, nil
}

type world struct {
	t               *testing.T
	service         *billing.Service
	store           *assistanttest.BillingStore
	spend           *assistanttest.Spend
	runs            *assistanttest.Runs
	audit           *audittest.Recorder
	now             time.Time
	admin, ada, bob context.Context
	adaID, bobID    uuid.UUID
	adminID         uuid.UUID
	general, direct uuid.UUID
	// secret is a private channel only admins can read.
	secret uuid.UUID
}

func newWorld(t *testing.T, fallback *billing.Fallback) *world {
	t.Helper()
	w := &world{
		t: t, runs: assistanttest.NewRuns(), spend: assistanttest.NewSpend(), audit: &audittest.Recorder{}, now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC),
		adaID: uuid.NewV7(), bobID: uuid.NewV7(), adminID: uuid.NewV7(), general: uuid.NewV7(), direct: uuid.NewV7(), secret: uuid.NewV7(),
	}
	w.store = assistanttest.NewBillingStore(w.runs)
	w.service = billing.NewService(billing.Ports{
		Store: w.store, Spend: w.spend, Sealer: assistanttest.Sealer{}, Models: assistanttest.TestModels, Audit: w.audit, Fallback: fallback,
		Channels: channels{
			kinds:  map[uuid.UUID]chat.Kind{w.general: chat.KindPublic, w.direct: chat.KindDirect, w.secret: chat.KindPrivate},
			owners: map[uuid.UUID]uuid.UUID{w.general: w.adaID},
		},
		Admins: admins{w.adminID}, Now: func() time.Time { return w.now }, RunsPerHour: 30,
	})
	w.admin = as(t, w.adminID, identity.RoleAdmin)
	w.ada, w.bob = as(t, w.adaID, identity.RoleMember), as(t, w.bobID, identity.RoleMember)
	return w
}

func as(t *testing.T, id uuid.UUID, role identity.Role) context.Context {
	return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()})
}

func (w *world) create(ctx context.Context, in billing.NewKey) billing.KeyView {
	w.t.Helper()
	if in.Secret == "" {
		in.Secret = "sk-test-" + runs.Secret(uuid.NewV7().String()[:8])
	}
	k, err := w.service.CreateKey(ctx, in)
	if err != nil {
		w.t.Fatalf("create %+v: %v", in.Scope, err)
	}
	return k
}

func (w *world) bill(trigger runs.Trigger, provider string) runs.Bill {
	return runs.Bill{Trigger: trigger, ChannelID: w.general, PersonID: w.adaID, Provider: provider, Priced: true, At: w.now}
}

// paid records a finished run paid by c that cost usd, as the answerer does.
func (w *world) paid(c runs.Charge, usd float64) {
	w.t.Helper()
	run := runs.Run{ID: uuid.NewV7(), RequestedBy: c.PersonID, ChannelID: w.general, StartedAt: c.At, KeyID: c.KeyID, KeyScope: c.KeyScope}
	if _, err := w.runs.StartRun(w.t.Context(), run, 1000); err != nil {
		w.t.Fatal(err)
	}
	run.Usage = runs.Usage{Model: "claude-sonnet-5-5", CostUSD: usd, InputTokens: 10, OutputTokens: 5}
	if err := w.runs.FinishRun(w.t.Context(), run); err != nil {
		w.t.Fatal(err)
	}
	w.service.Settle(w.t.Context(), c, usd)
}

func (w *world) charge(b runs.Bill) (runs.Charge, chat.AnswerProblem) {
	w.t.Helper()
	c, problem, err := w.service.Charge(w.t.Context(), b)
	if err != nil {
		w.t.Fatal(err)
	}
	return c, problem
}

func TestTheKeyThatPaysIsOpenedOnlyForTheCall(t *testing.T) {
	w := newWorld(t, nil)
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemNoOrganizationKey {
		t.Fatalf("without keys: %s", problem)
	}
	k := w.create(w.admin, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "anthropic", Secret: "sk-ant-secret-1234"})
	if sealed := w.store.SealedOf(k.ID); bytes.Contains(sealed, []byte("sk-ant-secret-1234")) {
		t.Errorf("stored in the clear: %q", sealed)
	}
	c, problem := w.charge(w.bill(runs.TriggerMention, "anthropic"))
	if problem != "" || c.Secret != "sk-ant-secret-1234" || c.KeyID != k.ID || c.KeyScope != runs.ScopeOrganization {
		t.Errorf("charge %+v %s", c, problem)
	}
	if _, problem := w.charge(w.bill(runs.TriggerMention, "openai")); problem != chat.ProblemWrongProvider {
		t.Errorf("an openai model: %s", problem)
	}
	if k.Last4 != "1234" {
		t.Errorf("last four %q", k.Last4)
	}
}

func TestTheConfiguredKeyPaysOnlyWhileTheStoreHasNone(t *testing.T) {
	w := newWorld(t, &billing.Fallback{Provider: "anthropic", Secret: "configured"})
	if c, problem := w.charge(w.bill(runs.TriggerDirect, "anthropic")); problem != "" || c.Secret != "configured" || c.KeyID != uuid.Nil() {
		t.Errorf("fallback %+v %s", c, problem)
	}
	k := w.create(w.admin, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "anthropic"})
	if c, _ := w.charge(w.bill(runs.TriggerDirect, "anthropic")); c.KeyID != k.ID {
		t.Errorf("the stored key does not replace the configured one: %+v", c)
	}
	if _, err := w.service.SetPolicy(w.admin, billing.PolicyChannelAndUser); err != nil {
		t.Fatal(err)
	}
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemNoChannelKey {
		t.Errorf("channel_and_user uses the organization's key: %s", problem)
	}
}

func TestACallOverALimitIsRefusedWithTheReason(t *testing.T) {
	w := newWorld(t, nil)
	org := w.create(w.admin, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "anthropic", MonthlyLimit: new(billing.Micros(1_000_000))})
	c, problem := w.charge(w.bill(runs.TriggerMention, "anthropic"))
	if problem != "" {
		t.Fatal(problem)
	}
	w.paid(c, 0.6)
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != "" {
		t.Errorf("under the limit: %s", problem)
	}
	w.paid(c, 0.4)
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemOrganizationLimit {
		t.Errorf("at the limit: %s", problem)
	}
	// A new month starts from nothing.
	w.now = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != "" {
		t.Errorf("next month: %s", problem)
	}
	if _, problem := w.charge(unpricedBill(w)); problem != chat.ProblemUnpriced {
		t.Errorf("an unpriced model under a limit: %s", problem)
	}
	if _, err := w.service.SetLimits(w.admin, org.ID, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, problem := w.charge(unpricedBill(w)); problem != "" {
		t.Errorf("an unpriced model without a limit: %s", problem)
	}
}

func TestEachPersonHasALimitOnTheOrganizationsKey(t *testing.T) {
	w := newWorld(t, nil)
	w.create(w.admin, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "anthropic", PersonLimit: new(billing.Micros(500_000))})
	c, _ := w.charge(w.bill(runs.TriggerMention, "anthropic"))
	w.paid(c, 0.5)
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemPersonLimit {
		t.Errorf("ada at her limit: %s", problem)
	}
	bob := w.bill(runs.TriggerMention, "anthropic")
	bob.PersonID = w.bobID
	if _, problem := w.charge(bob); problem != "" {
		t.Errorf("bob: %s", problem)
	}
	if _, err := w.service.SetPersonLimit(w.ada, w.adaID, 2_000_000); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a member raises her own limit: %v", err)
	}
	if _, err := w.service.SetPersonLimit(w.admin, w.adaID, 2_000_000); err != nil {
		t.Fatal(err)
	}
	if e := w.audit.Entries(); e[len(e)-1].Action != audit.AIPersonLimitSet || e[len(e)-1].Details["monthlyLimitUsd"] != "2" {
		t.Errorf("the limit's audit entry %+v", e[len(e)-1])
	}
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != "" {
		t.Errorf("ada with her own limit: %s", problem)
	}
	if err := w.service.DeletePersonLimit(w.admin, w.adaID); err != nil {
		t.Fatal(err)
	}
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemPersonLimit {
		t.Errorf("the default again: %s", problem)
	}
}

func TestChannelAndPersonalKeysPayTheirSides(t *testing.T) {
	w := newWorld(t, nil)
	if _, err := w.service.SetPolicy(w.admin, billing.PolicyChannelAndUser); err != nil {
		t.Fatal(err)
	}
	ch := w.create(w.ada, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: w.general, Provider: "anthropic", MonthlyLimit: new(billing.Micros(0))})
	own := w.create(w.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "anthropic"})
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemChannelLimit {
		t.Errorf("a channel key with a limit of 0: %s", problem)
	}
	if c, problem := w.charge(w.bill(runs.TriggerDirect, "anthropic")); problem != "" || c.KeyID != own.ID {
		t.Errorf("ada's own use: %+v %s", c, problem)
	}
	if ch.OwnerID != w.general || own.OwnerID != w.adaID {
		t.Errorf("owners %s %s", ch.OwnerID, own.OwnerID)
	}
}

func TestOnlyThoseWhoManageAScopeManageItsKeys(t *testing.T) {
	w := newWorld(t, nil)
	for name, tc := range map[string]struct {
		ctx  context.Context
		in   billing.NewKey
		want error
	}{
		"a member, the organization's": {w.ada, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "anthropic"}, assistant.ErrForbidden},
		"a member of a channel":        {w.bob, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: w.general, Provider: "anthropic"}, assistant.ErrForbidden},
		"a direct conversation":        {w.admin, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: w.direct, Provider: "anthropic"}, assistant.ErrInvalidInput},
		"a channel one cannot read":    {w.admin, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: uuid.NewV7(), Provider: "anthropic"}, assistant.ErrNotFound},
		"an unknown provider":          {w.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "nobody"}, assistant.ErrInvalidInput},
		"a short key":                  {w.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "anthropic", Secret: "short"}, assistant.ErrInvalidInput},
		"a key with a space": {
			w.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "anthropic", Secret: "sk-ant 123456"}, assistant.ErrInvalidInput,
		},
		"a person limit on a person": {
			w.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "anthropic", PersonLimit: new(billing.Micros(1))}, assistant.ErrInvalidInput,
		},
	} {
		if tc.in.Secret == "" {
			tc.in.Secret = "placeholder-key"
		}
		if _, err := w.service.CreateKey(tc.ctx, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	adas := w.create(w.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "anthropic"})
	ch := w.create(w.ada, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: w.general, Provider: "anthropic"})
	// Someone else's key is not found, as if it did not exist.
	if err := w.service.DeleteKey(w.bob, adas.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("bob deletes ada's key: %v", err)
	}
	if _, err := w.service.ReplaceSecret(w.bob, ch.ID, "sk-test-87654321"); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("bob replaces the channel's key: %v", err)
	}
	if _, err := w.service.SetLimits(w.admin, ch.ID, new(billing.Micros(5)), nil); err != nil {
		t.Errorf("an admin limits a channel key: %v", err)
	}
	if listed, err := w.service.Keys(w.bob, billing.KeyFilter{Scope: runs.ScopePerson}); err != nil || len(listed) != 0 {
		t.Errorf("bob's keys %+v, %v", listed, err)
	}
	if _, err := w.service.Keys(w.bob, billing.KeyFilter{Scope: runs.ScopeOrganization}); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("bob lists the organization's: %v", err)
	}
	if listed, _ := w.service.Keys(w.admin, billing.KeyFilter{Scope: runs.ScopeChannel}); len(listed) != 1 {
		t.Errorf("an admin's channel keys %+v", listed)
	}
	if err := w.service.DeleteKey(w.ada, adas.ID); err != nil {
		t.Errorf("ada deletes her own: %v", err)
	}
	for _, e := range w.audit.Entries() {
		if e.Action == audit.AIKeyCreated && (e.Details["provider"] != "anthropic" || e.Details["scope"] == "") {
			t.Errorf("audit %+v", e)
		}
	}
}

func TestSpendThatCannotBeCountedIsCountedFromTheRuns(t *testing.T) {
	w := newWorld(t, nil)
	k := w.create(w.admin, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "anthropic", MonthlyLimit: new(billing.Micros(1_000_000))})
	c, _ := w.charge(w.bill(runs.TriggerMention, "anthropic"))
	w.spend.Fail = true
	w.paid(c, 1)
	// The kept spend missed it, a new sum from the runs does not.
	fresh := billing.NewService(billing.Ports{
		Store: w.store, Spend: assistanttest.NewSpend(), Sealer: assistanttest.Sealer{}, Models: assistanttest.TestModels,
		Now: func() time.Time { return w.now },
	})
	if _, problem, _ := fresh.Charge(t.Context(), w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemOrganizationLimit {
		t.Errorf("summed from the runs: %s", problem)
	}
	listed, _ := fresh.Keys(w.admin, billing.KeyFilter{Scope: runs.ScopeOrganization})
	if len(listed) != 1 || listed[0].ID != k.ID || listed[0].SpentThisMonth != 1_000_000 {
		t.Errorf("listed %+v", listed)
	}
}

func TestUsageIsEveryonesForAdminsAndOnesOwnOtherwise(t *testing.T) {
	w := newWorld(t, &billing.Fallback{Provider: "anthropic", Secret: "configured"})
	c, _ := w.charge(w.bill(runs.TriggerMention, "anthropic"))
	w.paid(c, 0.25)
	c.PersonID = w.bobID
	w.paid(c, 0.5)
	all, err := w.service.Usage(w.admin, w.now, billing.ByPerson)
	if err != nil || len(all) != 2 || all[0].Group != w.bobID.String() || all[0].Cost != 500_000 {
		t.Errorf("admin %+v, %v", all, err)
	}
	own, _ := w.service.Usage(w.ada, w.now, billing.ByModel)
	if len(own) != 1 || own[0].Group != "claude-sonnet-5-5" || own[0].Cost != 250_000 || own[0].Runs != 1 {
		t.Errorf("ada's %+v", own)
	}
	byChannel, _ := w.service.Usage(w.admin, w.now, billing.ByChannel)
	if len(byChannel) != 1 || byChannel[0].Group != w.general.String() || byChannel[0].Runs != 2 {
		t.Errorf("by channel %+v", byChannel)
	}
	if _, err := w.service.Usage(w.ada, w.now, "assistant"); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("an unknown grouping: %v", err)
	}
}

func TestASpendThatCannotBeReadFailsTheCallAndUsesUpNoLimit(t *testing.T) {
	w := newWorld(t, nil)
	w.create(w.admin, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "anthropic",
		MonthlyLimit: new(billing.Micros(1_000_000)), PersonLimit: new(billing.Micros(500_000))})
	w.spend.Unreadable = true
	if _, problem, err := w.service.Charge(t.Context(), w.bill(runs.TriggerMention, "anthropic")); err == nil || problem != "" {
		t.Errorf("an unreadable spend gives %q, %v; want an error and no problem", problem, err)
	}
}

func TestTheConfiguredKeyKeepsThePersonsLimit(t *testing.T) {
	w := newWorld(t, &billing.Fallback{Provider: "anthropic", Secret: "configured"})
	if _, problem := w.charge(unpricedBill(w)); problem != "" {
		t.Errorf("an unpriced model without a limit: %s", problem)
	}
	if _, err := w.service.SetPersonLimit(w.admin, w.adaID, 500_000); err != nil {
		t.Fatal(err)
	}
	unpriced := w.bill(runs.TriggerMention, "anthropic")
	unpriced.Priced = false
	if _, problem := w.charge(unpriced); problem != chat.ProblemUnpriced {
		t.Errorf("an unpriced model under ada's limit: %s", problem)
	}
	c, problem := w.charge(w.bill(runs.TriggerMention, "anthropic"))
	if problem != "" || c.KeyID != uuid.Nil() || c.KeyScope != runs.ScopeOrganization {
		t.Fatalf("fallback %+v %s", c, problem)
	}
	w.paid(c, 0.5)
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemPersonLimit {
		t.Errorf("ada at her limit on the configured key: %s", problem)
	}
	// Recounted from the runs: the configured key's are those without a key id.
	fresh := billing.NewService(billing.Ports{Store: w.store, Spend: assistanttest.NewSpend(), Sealer: assistanttest.Sealer{},
		Models: assistanttest.TestModels, Fallback: &billing.Fallback{Provider: "anthropic", Secret: "configured"}, Now: func() time.Time { return w.now }})
	if _, problem, _ := fresh.Charge(t.Context(), w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemPersonLimit {
		t.Errorf("summed from the runs: %s", problem)
	}
	bob := w.bill(runs.TriggerMention, "anthropic")
	bob.PersonID = w.bobID
	if _, problem := w.charge(bob); problem != "" {
		t.Errorf("bob has no limit: %s", problem)
	}
}

func unpricedBill(w *world) runs.Bill {
	b := w.bill(runs.TriggerMention, "anthropic")
	b.Priced = false
	return b
}

func TestKeyedProvidersFollowThePolicyAndTheChannelsOneCanRead(t *testing.T) {
	w := newWorld(t, &billing.Fallback{Provider: "anthropic", Secret: "configured"})
	w.create(w.admin, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: w.secret, Provider: "openai"})
	w.keyed(billing.PolicyOrganization, "anthropic")
	w.keyed(billing.PolicyMixed, "anthropic")
	// Neither the configured key nor the private channel's, which ada cannot read.
	w.keyed(billing.PolicyChannelAndUser)
	w.create(w.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "anthropic"})
	w.keyed(billing.PolicyChannelAndUser, "anthropic")
	w.create(w.ada, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: w.general, Provider: "openai"})
	w.keyed(billing.PolicyChannelAndUser, "anthropic", "openai")
	w.keyed(billing.PolicyOrganization, "anthropic")
}

// keyed sets the policy and checks the providers ada's assistants could
// be paid with.
func (w *world) keyed(policy billing.Policy, want ...string) {
	w.t.Helper()
	if _, err := w.service.SetPolicy(w.admin, policy); err != nil {
		w.t.Fatal(err)
	}
	got, err := w.service.KeyedProviders(w.ada)
	if err != nil || len(got) != len(want) {
		w.t.Errorf("%s: %v, %v; want %v", policy, got, err, want)
	}
	for _, p := range want {
		if !got[p] {
			w.t.Errorf("%s: %s missing from %v", policy, p, got)
		}
	}
}
