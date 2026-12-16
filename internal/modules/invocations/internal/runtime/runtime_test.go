// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runtime_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// Only an assistant is hosted, only a person's or the organization's own
// service account with a webhook and the opt-in is external; every other
// account is none.
func TestTheRuntimeIsDerivedFromTheAccount(t *testing.T) {
	external := runtime.Account{Kind: identity.KindService, Webhook: true, OptedIn: true}
	for _, tc := range []struct {
		name    string
		account runtime.Account
		want    runtime.Runtime
	}{
		{"an assistant", runtime.Account{Kind: identity.KindAssistant}, runtime.Hosted},
		{"an assistant with a webhook", runtime.Account{Kind: identity.KindAssistant, Webhook: true, OptedIn: true}, runtime.Hosted},
		{"a service account with a webhook and the opt-in", external, runtime.External},
		{"a service account without a webhook", runtime.Account{Kind: identity.KindService, OptedIn: true}, runtime.None},
		{"a service account without the opt-in", runtime.Account{Kind: identity.KindService, Webhook: true}, runtime.None},
		{"an integration's account", with(external, func(a *runtime.Account) { a.Integration = true }), runtime.None},
		{"a workflow's account", with(external, func(a *runtime.Account) { a.Keyless = true }), runtime.None},
		{"a provisioning connection's account", with(external, func(a *runtime.Account) { a.Provisioning = true }), runtime.None},
		{"a person", runtime.Account{Kind: identity.KindPerson, Webhook: true, OptedIn: true}, runtime.None},
		{"an unknown kind", runtime.Account{Kind: "robot", Webhook: true, OptedIn: true}, runtime.None},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runtime.Of(tc.account)
			if got != tc.want {
				t.Errorf("%+v is %q, want %q", tc.account, got, tc.want)
			}
		})
	}
}

func with(a runtime.Account, change func(*runtime.Account)) runtime.Account {
	change(&a)
	return a
}
