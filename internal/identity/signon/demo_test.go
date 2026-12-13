// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon_test

import (
	"context"
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
)

// The sign-in page offers a demo visit only in demo mode, and a visitor
// adds no provider, which would send their data out of the demo.
func TestTheSignInPageOffersTheDemoOnlyInDemoMode(t *testing.T) {
	ctx := context.Background()
	off := identitytest.NewStack(t)
	options, err := signon.New(off.Service, off.Store).PublicSignOn(ctx)
	if err != nil || options.Demo {
		t.Fatalf("sign-on options outside demo mode offer the demo: %v, %v", options.Demo, err)
	}
	on := identitytest.NewStack(t, identity.WithDemo(identity.DemoSettings{Language: "de", MaxVisitors: 10}))
	signOns := signon.New(on.Service, on.Store)
	if options, _ := signOns.PublicSignOn(ctx); !options.Demo {
		t.Error("the sign-on options do not offer the demo")
	}
	visit, err := visitors.New(on.Service, on.Store).StartDemoVisit(identitytest.From("203.0.113.7"), "Firefox")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := signOns.CreateSignOnProvider(on.As(visit.Token), signon.SignOnProviderChange{}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a sign-on provider in demo mode = %v, want ErrForbidden", err)
	}
}
