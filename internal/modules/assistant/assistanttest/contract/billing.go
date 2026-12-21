// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// billingCases are what a billing.Store holds of who pays for the
// assistants: the policy, the keys and their limits, and what was spent.
var billingCases = cases{
	{"the policy and the search model are the organization's, one each", policyAndSearch},
	{"a key is stored sealed, one per owner and provider", storedKeys},
	{"a key's secret and limits are replaced and the key deleted", changedKeys},
	{"a person's own limit is set, listed and deleted", personLimits},
	{"what a key paid and the usage are summed from the runs", spentAndUsage},
	{"the busiest requesters count the runs of the hourly limit", busiestRequesters},
}

var billingEvent = assistant.Event{Type: assistant.BillingChanged}

func policyAndSearch(t *testing.T, s Stores) {
	ctx, admin := t.Context(), uuid.NewV7()
	if got := must(s.Billing.Policy(ctx))(t); got != billing.PolicyOrganization {
		t.Errorf("no policy yet: %q", got)
	}
	for _, p := range []billing.Policy{billing.PolicyMixed, billing.PolicyOrganization, billing.PolicyMixed} {
		if err := s.Billing.SetPolicy(ctx, p, admin, at(1), billingEvent); err != nil {
			t.Fatal(err)
		}
	}
	if got := must(s.Billing.Policy(ctx))(t); got != billing.PolicyMixed {
		t.Errorf("the last policy: %q", got)
	}
	if got := must(s.Billing.SearchModel(ctx))(t); got.On() {
		t.Errorf("no search model yet: %+v", got)
	}
	model := embeddings.SearchModel{Provider: "openai", Model: "embed"}
	if err := s.Billing.SetSearchModel(ctx, model, admin, at(2), billingEvent); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Billing.SearchModel(ctx))(t); got != model {
		t.Errorf("the search model: %+v", got)
	}
	if err := s.Billing.SetSearchModel(ctx, embeddings.SearchModel{}, admin, at(3), billingEvent); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Billing.SearchModel(ctx))(t); got.On() {
		t.Errorf("the search turned off: %+v", got)
	}
}

// key is a key of scope and owner for provider made at minute.
func key(scope runs.KeyScope, owner uuid.UUID, provider string, minute int) billing.Key {
	return billing.Key{
		ID: uuid.NewV7(), Scope: scope, OwnerID: owner, Provider: provider, Last4: "abcd",
		CreatedBy: uuid.NewV7(), CreatedAt: at(minute), UpdatedAt: at(minute),
	}
}

// insertKey stores k sealed as its provider's name.
func insertKey(t *testing.T, s Stores, k billing.Key) billing.Key {
	t.Helper()
	if err := s.Billing.InsertKey(t.Context(), k, []byte("sealed "+k.Provider), billingEvent); err != nil {
		t.Fatal(err)
	}
	return k
}

func keyIDs(keys []billing.Key) []uuid.UUID {
	out := make([]uuid.UUID, len(keys))
	for i, k := range keys {
		out[i] = k.ID
	}
	return out
}

func storedKeys(t *testing.T, s Stores) {
	ctx, channel, other := t.Context(), uuid.NewV7(), uuid.NewV7()
	limit := billing.Micros(5_000_000)
	in := key(runs.ScopeOrganization, uuid.UUID{}, "anthropic", 3)
	in.MonthlyLimit, in.PersonLimit = &limit, &limit
	insertKey(t, s, in)
	got := must(s.Billing.Key(ctx, in.ID))(t)
	if got.Scope != runs.ScopeOrganization || got.OwnerID != (uuid.UUID{}) || got.Provider != "anthropic" || got.Last4 != "abcd" ||
		got.CreatedBy != in.CreatedBy || !got.CreatedAt.Equal(at(3)) || !got.UpdatedAt.Equal(at(3)) ||
		got.MonthlyLimit == nil || *got.MonthlyLimit != limit || got.PersonLimit == nil {
		t.Errorf("stored: %+v", got)
	}
	if sealed := must(s.Billing.Sealed(ctx, in.ID))(t); string(sealed) != "sealed anthropic" {
		t.Errorf("sealed: %q", sealed)
	}
	for _, again := range []billing.Key{key(runs.ScopeOrganization, uuid.UUID{}, "anthropic", 4), key(runs.ScopeChannel, channel, "openai", 1)} {
		if again.Scope == runs.ScopeChannel {
			insertKey(t, s, again)
			again = key(runs.ScopeChannel, channel, "openai", 4)
		}
		if err := s.Billing.InsertKey(ctx, again, []byte("x"), billingEvent); !errors.Is(err, assistant.ErrConflict) {
			t.Errorf("a second %s key of its owner: %v", again.Provider, err)
		}
	}
	second := insertKey(t, s, key(runs.ScopeChannel, other, "openai", 2))
	third := insertKey(t, s, key(runs.ScopeChannel, channel, "anthropic", 3))
	if got := keyIDs(must(s.Billing.Keys(ctx, runs.ScopeChannel, nil))(t)); len(got) != 3 || got[1] != second.ID || got[2] != third.ID {
		t.Errorf("the channels' keys, oldest first: %v", got)
	}
	if got := must(s.Billing.Keys(ctx, runs.ScopeChannel, []uuid.UUID{other}))(t); !slices.Equal(keyIDs(got), []uuid.UUID{second.ID}) {
		t.Errorf("one channel's keys: %v", keyIDs(got))
	}
	if _, err := s.Billing.Key(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown key: %v", err)
	}
	if _, err := s.Billing.Sealed(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown key's secret: %v", err)
	}
}

func changedKeys(t *testing.T, s Stores) {
	ctx := t.Context()
	k := insertKey(t, s, key(runs.ScopePerson, uuid.NewV7(), "anthropic", 1))
	if err := s.Billing.ReplaceSecret(ctx, k.ID, []byte("new"), "wxyz", at(2), billingEvent); err != nil {
		t.Fatal(err)
	}
	monthly := billing.Micros(1_000_000)
	if err := s.Billing.SetLimits(ctx, k.ID, &monthly, nil, at(3), billingEvent); err != nil {
		t.Fatal(err)
	}
	got := must(s.Billing.Key(ctx, k.ID))(t)
	if got.Last4 != "wxyz" || got.MonthlyLimit == nil || *got.MonthlyLimit != monthly || got.PersonLimit != nil ||
		!got.UpdatedAt.Equal(at(3)) || !got.CreatedAt.Equal(at(1)) {
		t.Errorf("changed: %+v", got)
	}
	if sealed := must(s.Billing.Sealed(ctx, k.ID))(t); string(sealed) != "new" {
		t.Errorf("the new secret: %q", sealed)
	}
	if err := s.Billing.SetLimits(ctx, k.ID, nil, nil, at(4), billingEvent); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Billing.Key(ctx, k.ID))(t); got.MonthlyLimit != nil {
		t.Errorf("no limit: %+v", got)
	}
	if err := s.Billing.DeleteKey(ctx, k.ID, billingEvent); err != nil {
		t.Fatal(err)
	}
	unknown := uuid.NewV7()
	for name, err := range map[string]error{
		"read":     second(s.Billing.Key(ctx, k.ID)),
		"replaced": s.Billing.ReplaceSecret(ctx, unknown, []byte("x"), "abcd", at(5), billingEvent),
		"limited":  s.Billing.SetLimits(ctx, unknown, nil, nil, at(5), billingEvent),
		"deleted":  s.Billing.DeleteKey(ctx, k.ID, billingEvent),
	} {
		if !errors.Is(err, assistant.ErrNotFound) {
			t.Errorf("a gone key %s: %v", name, err)
		}
	}
}

func personLimits(t *testing.T, s Stores) {
	ctx, ada, bob, admin := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	if got := must(s.Billing.PersonLimit(ctx, ada))(t); got != nil {
		t.Errorf("no limit yet: %v", *got)
	}
	for _, l := range []billing.PersonLimit{
		{UserID: bob, MonthlyLimit: 7, UpdatedBy: admin, UpdatedAt: at(1)},
		{UserID: ada, MonthlyLimit: 1, UpdatedBy: admin, UpdatedAt: at(1)},
		{UserID: ada, MonthlyLimit: 3, UpdatedBy: admin, UpdatedAt: at(2)},
	} {
		if err := s.Billing.SetPersonLimit(ctx, l, billingEvent); err != nil {
			t.Fatal(err)
		}
	}
	if got := must(s.Billing.PersonLimit(ctx, ada))(t); got == nil || *got != 3 {
		t.Errorf("ada's limit: %v", got)
	}
	all := must(s.Billing.PersonLimits(ctx))(t)
	if len(all) != 2 || all[0].UserID != ada || all[0].MonthlyLimit != 3 || !all[0].UpdatedAt.Equal(at(2)) || all[0].UpdatedBy != admin || all[1].UserID != bob {
		t.Errorf("every limit, by person: %+v", all)
	}
	if err := s.Billing.DeletePersonLimit(ctx, ada, billingEvent); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Billing.PersonLimit(ctx, ada))(t); got != nil {
		t.Errorf("deleted: %v", *got)
	}
	if err := s.Billing.DeletePersonLimit(ctx, ada, billingEvent); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted again: %v", err)
	}
}

// paid starts and finishes r, paid by k with cost dollars.
func paid(t *testing.T, s Stores, r runs.Run, k billing.Key, model string, cost float64) runs.Run {
	t.Helper()
	start(t, s, r)
	done := r.StartedAt
	r.State, r.FinishedAt, r.KeyID, r.KeyScope, r.Provider = chat.AnswerDone, &done, k.ID, k.Scope, k.Provider
	r.Usage = runs.Usage{Model: model, InputTokens: 10, OutputTokens: 2, CostUSD: cost}
	if err := s.Runs.FinishRun(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

func spentAndUsage(t *testing.T, s Stores) {
	ctx, ada, bob, bot := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	org := insertKey(t, s, key(runs.ScopeOrganization, uuid.UUID{}, "anthropic", 1))
	other := insertKey(t, s, key(runs.ScopePerson, ada, "openai", 1))
	fallback := billing.Key{Scope: runs.ScopeOrganization, Provider: "anthropic"}
	first := paid(t, s, run(ada, bot, runs.TriggerMention, 10), org, "claude", 0.25)
	paid(t, s, run(bob, bot, runs.TriggerMention, 11), org, "claude", 0.5)
	paid(t, s, run(ada, bot, runs.TriggerEvaluation, 12), other, "gpt", 2)
	paid(t, s, run(ada, bot, runs.TriggerMention, 13), fallback, "claude", 0.125)
	paid(t, s, run(ada, bot, runs.TriggerMention, 40), org, "claude", 4)
	if got := must(s.Billing.Spent(ctx, org.ID, nil, at(10), at(40)))(t); got != 750_000 {
		t.Errorf("the key in the span: %d", got)
	}
	if got := must(s.Billing.Spent(ctx, org.ID, &ada, at(10), at(41)))(t); got != 4_250_000 {
		t.Errorf("ada's on the key: %d", got)
	}
	if got := must(s.Billing.Spent(ctx, uuid.UUID{}, nil, at(0), at(59)))(t); got != 125_000 {
		t.Errorf("the fallback key's: %d", got)
	}
	byPerson := must(s.Billing.Usage(ctx, billing.UsageQuery{From: at(10), To: at(40), By: billing.ByPerson}))(t)
	if len(byPerson) != 2 || byPerson[0].Group != ada.String() || byPerson[0].Runs != 3 || byPerson[0].Cost != 2_375_000 || byPerson[0].InputTokens != 30 ||
		byPerson[1].Group != bob.String() || byPerson[1].OutputTokens != 2 {
		t.Errorf("by person, the most first: %+v", byPerson)
	}
	byChannel := must(s.Billing.Usage(ctx, billing.UsageQuery{From: at(10), To: at(40), By: billing.ByChannel, PersonID: &ada}))(t)
	if len(byChannel) != 3 || byChannel[0].Group != "evaluations" || byChannel[1].Group != first.ChannelID.String() {
		t.Errorf("ada's by channel, an evaluation's apart: %+v", byChannel)
	}
	byModel := must(s.Billing.Usage(ctx, billing.UsageQuery{From: at(10), To: at(40), By: billing.ByModel}))(t)
	if len(byModel) != 2 || byModel[0].Group != "gpt" || byModel[0].Provider != "openai" || byModel[1].Group != "claude" || byModel[1].Runs != 3 {
		t.Errorf("by model: %+v", byModel)
	}
}

// busiestRequesters: the runs since a time count per person, most first,
// without evaluations, embeddings and searches, as the hourly limit
// counts them.
func busiestRequesters(t *testing.T, s Stores) {
	ada, bob, bot := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	start(t, s, run(ada, bot, runs.TriggerMention, 5))
	start(t, s, run(ada, bot, runs.TriggerMention, 20))
	start(t, s, run(ada, bot, runs.TriggerMention, 21))
	start(t, s, run(ada, bot, runs.TriggerEvaluation, 22))
	start(t, s, run(bob, bot, runs.TriggerEmbed, 23))
	start(t, s, run(bob, bot, runs.TriggerSearch, 24))
	start(t, s, run(bob, bot, runs.TriggerMention, 25))
	all := must(s.Billing.BusiestRequesters(t.Context(), at(10), 100))(t)
	got := slices.DeleteFunc(all, func(r billing.Requested) bool { return r.PersonID != ada && r.PersonID != bob })
	want := []billing.Requested{{PersonID: ada, Runs: 2}, {PersonID: bob, Runs: 1}}
	if !slices.Equal(got, want) {
		t.Errorf("busiest = %+v, want %+v", got, want)
	}
}

// second is the error of a lookup.
func second[T any](_ T, err error) error { return err }
