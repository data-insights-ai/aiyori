// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
)

// calls ask a sign-in for "calls" and, with the installation's app, for
// their "records" too, as the meetings module does.
func calls(_ context.Context, installation bool) ([]string, error) {
	if installation {
		return []string{"calls", "records"}, nil
	}
	return []string{"calls"}, nil
}

// A sign-in asks for what the other modules ask besides the accesses:
// with the installation's app, the calls' transcripts too; with the
// person's own client, calls alone. The account named is preselected.
func TestASignInAsksForWhatOtherModulesAskBesidesTheAccesses(t *testing.T) {
	service := google.NewService(google.Ports{})
	service.AskAlso(calls)
	b := builtin{asked: service, google: googleapi.New(http.DefaultClient)}
	installed := connectors.BuiltinClient{ID: "installed", Secret: "secret"}
	got, err := b.App(t.Context(), "https://chat.example.org/back", []string{"drive"}, "ada@example.org", installed)
	if err != nil || got.Provider.ClientID != "installed" || got.Provider.AuthParams.Get("login_hint") != "ada@example.org" || got.Revocation == "" {
		t.Fatalf("%+v %v", got, err)
	}
	if !slices.Contains(got.Provider.Scopes, "records") || !slices.Contains(got.Provider.Scopes, googleapi.ScopeDrive) {
		t.Errorf("installed: %v", got.Provider.Scopes)
	}
	got, err = b.App(t.Context(), "https://chat.example.org/back", nil, "", connectors.BuiltinClient{ID: "own", Secret: "s", Own: true})
	if err != nil || got.Provider.ClientID != "own" || !slices.Contains(got.Provider.Scopes, "calls") || slices.Contains(got.Provider.Scopes, "records") {
		t.Errorf("own: %+v %v", got.Provider, err)
	}
}
