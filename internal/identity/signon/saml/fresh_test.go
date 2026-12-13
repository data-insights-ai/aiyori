// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package saml

import (
	"testing"
	"time"

	"github.com/bds421/rho-kit/auth/saml/v2/samltest"

	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// A fresh sign-on asks the identity provider to authenticate again and is
// a recent sign-in only when the assertion says it did; one the provider
// answered from its own session is refused. A plain sign-on asks nothing.
func TestAFreshSAMLSignOnNeedsANewAuthentication(t *testing.T) {
	h := newHarness(t)
	if _, err := h.signOns.UpdateSignOnProvider(h.admin, h.provider.ID, signon.SignOnProviderChange{SignUpDomains: &[]string{"example.org"}}); err != nil {
		t.Fatal(err)
	}
	h.answer = func(a *samltest.Answer) { a.AuthnInstant = time.Now().Add(-time.Hour) }
	if _, err := h.signIn(signon.SignOnStart{Fresh: true}); err == nil {
		t.Error("a fresh sign-on the provider answered from its session signed in")
	}
	if !h.requested.ForceAuthn {
		t.Error("a fresh sign-on did not ask the provider to authenticate again")
	}
	out, err := h.signIn(signon.SignOnStart{})
	if err != nil || out.SignedIn == nil || h.requested.ForceAuthn {
		t.Fatalf("a plain sign-on: %+v, %v, ForceAuthn %v", out, err, h.requested.ForceAuthn)
	}
	h.answer = nil
	out, err = h.signIn(signon.SignOnStart{Fresh: true})
	if err != nil || out.SignedIn == nil {
		t.Fatalf("a fresh sign-on: %+v, %v", out, err)
	}
	if _, err := h.Service.Kernel().RequireFreshSession(h.As(out.SignedIn.Token)); err != nil {
		t.Errorf("a fresh SAML sign-on is no recent sign-in: %v", err)
	}
}
