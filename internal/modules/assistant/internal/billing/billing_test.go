// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// holding is what one owner holds: nothing, a key of the call's provider,
// or a key of another provider only.
type holding int

const (
	none holding = iota
	same
	other
)

func (h holding) String() string { return [...]string{"none", "same", "other"}[h] }

// situation is what asked: a mention in a channel or in a direct
// conversation of several people, a direct question, a slash command in a
// channel or in a direct conversation, or the observer of a channel and
// its answer (observe mode exists in channels only).
type situation struct {
	trigger runs.Trigger
	direct  bool
}

var (
	inChannel = situation{runs.TriggerMention, false}
	inGroup   = situation{runs.TriggerMention, true}
	question  = situation{runs.TriggerDirect, true}
	command   = situation{runs.TriggerCommand, false}
	commandDM = situation{runs.TriggerCommand, true}
	observing = situation{runs.TriggerObserve, false}
	observed  = situation{runs.TriggerObserveReply, false}
)

func (s situation) String() string {
	return map[situation]string{
		inChannel: "mention in a channel", inGroup: "mention in a group", question: "direct question",
		command: "command in a channel", commandDM: "command in a direct conversation",
		observing: "observe mode", observed: "an observer's answer",
	}[s]
}

// payers is the table of docs/explanation/assistants.md ("Who pays"):
// per policy and situation, the owners whose keys may pay, in order, and
// the side that pays.
var payers = map[billing.Policy]map[situation]side{
	billing.PolicyOrganization: {
		inChannel: {runs.PayerChannel, []runs.KeyScope{runs.ScopeOrganization}},
		inGroup:   {runs.PayerChannel, []runs.KeyScope{runs.ScopeOrganization}},
		question:  {runs.PayerPersonal, []runs.KeyScope{runs.ScopeOrganization}},
		command:   {runs.PayerPersonal, []runs.KeyScope{runs.ScopeOrganization}},
		commandDM: {runs.PayerPersonal, []runs.KeyScope{runs.ScopeOrganization}},
		observing: {runs.PayerChannel, []runs.KeyScope{runs.ScopeOrganization}},
	},
	billing.PolicyChannelAndUser: {
		inChannel: {runs.PayerChannel, []runs.KeyScope{runs.ScopeChannel}},
		inGroup:   {runs.PayerPersonal, []runs.KeyScope{runs.ScopePerson}},
		question:  {runs.PayerPersonal, []runs.KeyScope{runs.ScopePerson}},
		command:   {runs.PayerPersonal, []runs.KeyScope{runs.ScopePerson}},
		commandDM: {runs.PayerPersonal, []runs.KeyScope{runs.ScopePerson}},
		observing: {runs.PayerChannel, []runs.KeyScope{runs.ScopeChannel}},
	},
	billing.PolicyMixed: {
		inChannel: {runs.PayerChannel, []runs.KeyScope{runs.ScopeChannel, runs.ScopeOrganization}},
		inGroup:   {runs.PayerChannel, []runs.KeyScope{runs.ScopeChannel, runs.ScopeOrganization}},
		question:  {runs.PayerPersonal, []runs.KeyScope{runs.ScopePerson}},
		command:   {runs.PayerPersonal, []runs.KeyScope{runs.ScopePerson}},
		commandDM: {runs.PayerPersonal, []runs.KeyScope{runs.ScopePerson}},
		observing: {runs.PayerChannel, []runs.KeyScope{runs.ScopeChannel, runs.ScopeOrganization}},
	},
}

type side struct {
	payer  runs.Payer
	owners []runs.KeyScope
}

var missingKey = map[runs.KeyScope]chat.AnswerProblem{
	runs.ScopeOrganization: chat.ProblemNoOrganizationKey,
	runs.ScopeChannel:      chat.ProblemNoChannelKey,
	runs.ScopePerson:       chat.ProblemNoPersonalKey,
}

// Every policy, situation and what each of the organization, the channel
// and the person holds: 3 × 7 × 27 calls.
func TestResolvePayerCoversEveryCombination(t *testing.T) {
	// An observer's answer pays as its decision does.
	for _, situations := range payers {
		situations[observed] = situations[observing]
	}
	channel, person, elsewhere := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	owners := map[runs.KeyScope]uuid.UUID{runs.ScopeOrganization: uuid.Nil(), runs.ScopeChannel: channel, runs.ScopePerson: person}
	cases := 0
	for policy, situations := range payers {
		for at, want := range situations {
			call := billing.Call{Policy: policy, Trigger: at.trigger, Direct: at.direct, ChannelID: channel, PersonID: person, Provider: "anthropic"}
			if got := billing.SideOf(call); got != want.payer {
				t.Errorf("%s %s: paid by the %s side, want %s", policy, at, got, want.payer)
			}
			for _, held := range allHoldings() {
				cases++
				got, problem := billing.ResolvePayer(call, keysHeld(held, owners, elsewhere))
				wantScope, wantProblem := expect(want.owners, held)
				if problem != wantProblem || (wantProblem == "" && (got.Scope != wantScope || got.OwnerID != owners[wantScope] || got.Provider != "anthropic")) {
					t.Errorf("%s %s %v: %s %s %s, want %s %s", policy, at, held, got.Scope, got.OwnerID, problem, wantScope, wantProblem)
				}
			}
		}
	}
	if cases != 3*7*27 {
		t.Errorf("%d cases", cases)
	}
}

// expect reads the table: the first owner in order holding the provider
// pays; else wrongProvider if one holds another's, else the first is
// missing.
func expect(order []runs.KeyScope, held map[runs.KeyScope]holding) (runs.KeyScope, chat.AnswerProblem) {
	for _, scope := range order {
		if held[scope] == same {
			return scope, ""
		}
	}
	for _, scope := range order {
		if held[scope] == other {
			return "", chat.ProblemWrongProvider
		}
	}
	return "", missingKey[order[0]]
}

func allHoldings() []map[runs.KeyScope]holding {
	var out []map[runs.KeyScope]holding
	for _, org := range []holding{none, same, other} {
		for _, ch := range []holding{none, same, other} {
			for _, p := range []holding{none, same, other} {
				out = append(out, map[runs.KeyScope]holding{runs.ScopeOrganization: org, runs.ScopeChannel: ch, runs.ScopePerson: p})
			}
		}
	}
	return out
}

func key(scope runs.KeyScope, owner uuid.UUID, provider string) billing.Key {
	return billing.Key{ID: uuid.NewV7(), Scope: scope, OwnerID: owner, Provider: provider}
}

// The rows of the documentation, spelled out.
func TestResolvePayerFollowsTheDocumentedTable(t *testing.T) {
	channel, person := uuid.NewV7(), uuid.NewV7()
	org, ch := key(runs.ScopeOrganization, uuid.Nil(), "anthropic"), key(runs.ScopeChannel, channel, "anthropic")
	own := key(runs.ScopePerson, person, "anthropic")
	all := []billing.Key{org, ch, own}
	for name, tc := range map[string]struct {
		policy  billing.Policy
		trigger runs.Trigger
		keys    []billing.Key
		want    uuid.UUID
		problem chat.AnswerProblem
	}{
		"organization pays a mention":         {billing.PolicyOrganization, runs.TriggerMention, all, org.ID, ""},
		"organization pays a direct question": {billing.PolicyOrganization, runs.TriggerDirect, all, org.ID, ""},
		"the channel pays a mention":          {billing.PolicyChannelAndUser, runs.TriggerMention, all, ch.ID, ""},
		"the person pays their own":           {billing.PolicyChannelAndUser, runs.TriggerDirect, all, own.ID, ""},
		"no organization fallback":            {billing.PolicyChannelAndUser, runs.TriggerMention, []billing.Key{org}, uuid.Nil(), chat.ProblemNoChannelKey},
		"mixed: the channel first":            {billing.PolicyMixed, runs.TriggerMention, all, ch.ID, ""},
		"mixed: else the organization":        {billing.PolicyMixed, runs.TriggerMention, []billing.Key{org, own}, org.ID, ""},
		"mixed: the person, never the org":    {billing.PolicyMixed, runs.TriggerDirect, []billing.Key{org}, uuid.Nil(), chat.ProblemNoPersonalKey},
		"organization without a key": {
			billing.PolicyOrganization, runs.TriggerMention, []billing.Key{ch, own}, uuid.Nil(), chat.ProblemNoOrganizationKey,
		},
		"a key of another provider is no key": {
			billing.PolicyOrganization, runs.TriggerMention, []billing.Key{key(runs.ScopeOrganization, uuid.Nil(), "openai")}, uuid.Nil(),
			chat.ProblemWrongProvider,
		},
	} {
		call := billing.Call{Policy: tc.policy, Trigger: tc.trigger, ChannelID: channel, PersonID: person, Provider: "anthropic"}
		got, problem := billing.ResolvePayer(call, tc.keys)
		if got.ID != tc.want || problem != tc.problem {
			t.Errorf("%s: %s %s, want %s %s", name, got.ID, problem, tc.want, tc.problem)
		}
	}
	// A direct conversation of several people has no channel keys: under
	// channel_and_user each person pays their own question in it.
	group := billing.Call{
		Policy: billing.PolicyChannelAndUser, Trigger: runs.TriggerMention, Direct: true, ChannelID: channel, PersonID: person, Provider: "anthropic",
	}
	if got, problem := billing.ResolvePayer(group, all); got.ID != own.ID || problem != "" {
		t.Errorf("a group conversation: %s %s, want the person's key", got.ID, problem)
	}
	// The owner pays an evaluation: a person on the personal side, the
	// organization for its own assistant whatever the policy.
	evaluation := billing.Call{Policy: billing.PolicyChannelAndUser, Trigger: runs.TriggerEvaluation, PersonID: person, Provider: "anthropic"}
	if got, problem := billing.ResolvePayer(evaluation, all); got.ID != own.ID || problem != "" || billing.SideOf(evaluation) != runs.PayerPersonal {
		t.Errorf("a person's evaluation: %s %s", got.ID, problem)
	}
	// A person's own workflow's step is theirs to pay, like a task.
	workflow := billing.Call{Policy: billing.PolicyChannelAndUser, Trigger: runs.TriggerWorkflow, Personal: true, PersonID: person, Provider: "anthropic"}
	if got, problem := billing.ResolvePayer(workflow, all); got.ID != own.ID || problem != "" || billing.SideOf(workflow) != runs.PayerPersonal {
		t.Errorf("a person's own workflow: %s %s", got.ID, problem)
	}
	evaluation.Organization = true
	if got, problem := billing.ResolvePayer(evaluation, all); got.ID != org.ID || problem != "" || billing.SideOf(evaluation) != runs.PayerOrganization {
		t.Errorf("the organization's evaluation: %s %s", got.ID, problem)
	}
}

func TestLimitsAreWholeMicrodollarsWithinBounds(t *testing.T) {
	if m, err := billing.FromUSD(12.345678); err != nil || m != 12_345_678 || m.USD() != 12.345678 {
		t.Errorf("%d, %v", m, err)
	}
	for _, bad := range []float64{-1, 1_000_001} {
		if _, err := billing.FromUSD(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// keysHeld are the keys of held, and a key of the provider for each scope
// at an owner elsewhere, which never pays.
func keysHeld(held map[runs.KeyScope]holding, owners map[runs.KeyScope]uuid.UUID, elsewhere uuid.UUID) []billing.Key {
	var keys []billing.Key
	for scope, h := range held {
		if h != none {
			keys = append(keys, key(scope, owners[scope], map[holding]string{same: "anthropic", other: "openai"}[h]))
		}
		keys = append(keys, key(scope, elsewhere, "anthropic"))
	}
	return keys
}
