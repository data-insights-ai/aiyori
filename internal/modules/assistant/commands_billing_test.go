// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// newPaidCommands is the commands' world with ada's message in #general
// to read and the organization's helper as the default.
func newPaidCommands(t *testing.T) *rig {
	t.Helper()
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "Release on Friday")
	return a
}

func (a *rig) summarizeToday() string {
	a.t.Helper()
	got, ok, err := a.run(a.ada, a.general, module.SlashRun{Name: "summarize", Arguments: "today"})
	if err != nil || !ok {
		a.t.Fatal(ok, err)
	}
	return got.Problem
}

// A command is the personal side's even in a channel with its own key:
// under channel_and_user the person's key pays, the run records it and
// its cost is settled on it.
func TestACommandIsPaidByThePersonalSide(t *testing.T) {
	a := newPaidCommands(t)
	if _, err := a.bills.SetPolicy(a.admin, billing.PolicyChannelAndUser); err != nil {
		t.Fatal(err)
	}
	_, err := a.bills.CreateKey(a.ada, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: a.general, Provider: "anthropic", Secret: "sk-channel-1234"})
	if err != nil {
		t.Fatal(err)
	}
	if got := a.summarizeToday(); got != string(chat.ProblemNoPersonalKey) {
		t.Errorf("without a key of her own: %q", got)
	}
	if calls, recorded := a.writer.Calls(), a.runs.All(); len(calls) != 0 || len(recorded) != 0 {
		t.Fatalf("a refused command: calls %d, runs %d", len(calls), len(recorded))
	}
	key, err := a.bills.CreateKey(a.ada, billing.NewKey{
		Scope: runs.ScopePerson, Provider: "anthropic", Secret: "sk-ada-own-5678", MonthlyLimit: new(billing.Micros(500)),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Each call costs 400 of the 500: the second still runs, the third is
	// over her key's limit.
	for i, want := range []string{"", "", string(chat.ProblemPersonalLimit)} {
		if got := a.summarizeToday(); got != want {
			t.Errorf("command %d: %q, want %q", i+1, got, want)
		}
	}
	calls, recorded := a.writer.Calls(), a.runs.All()
	if len(calls) != 2 || calls[0].Secret != "sk-ada-own-5678" || len(recorded) != 2 {
		t.Fatalf("calls %+v, runs %d", calls, len(recorded))
	}
	if r := recorded[0]; r.KeyID != key.ID || r.KeyScope != runs.ScopePerson || r.Payer != runs.PayerPersonal || r.Provider != "anthropic" {
		t.Errorf("run %+v", r)
	}
}

// The other refusals of billing: keys of another provider only, and an
// unpriced model while a limit applies. Neither calls a model or records
// a run.
func TestBillingRefusalsAnswerACommandWithoutACall(t *testing.T) {
	a := newPaidCommands(t)
	bills, _ := assistanttest.NewBilling(a.runs, a.harness, nil, nil)
	a.billing = bills
	other, err := bills.CreateKey(a.admin, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "openai", Secret: "sk-openai-12345"})
	if err != nil {
		t.Fatal(err)
	}
	if got := a.summarizeToday(); got != string(chat.ProblemWrongProvider) {
		t.Errorf("only another provider's key: %q", got)
	}
	if err := bills.DeleteKey(a.admin, other.ID); err != nil {
		t.Fatal(err)
	}
	_, err = bills.CreateKey(a.admin, billing.NewKey{
		Scope: runs.ScopeOrganization, Provider: "anthropic", Secret: "sk-org-123456", MonthlyLimit: new(billing.Micros(1_000_000)),
	})
	if err != nil {
		t.Fatal(err)
	}
	unpriced := "claude-preview"
	if _, err := a.service.Update(a.admin, a.helper.ID, assistant.Change{Model: &unpriced}); err != nil {
		t.Fatal(err)
	}
	if got := a.summarizeToday(); got != string(chat.ProblemUnpriced) {
		t.Errorf("an unpriced model under a limit: %q", got)
	}
	if calls, recorded := a.writer.Calls(), a.runs.All(); len(calls) != 0 || len(recorded) != 0 {
		t.Errorf("calls %d, runs %d", len(calls), len(recorded))
	}
}
