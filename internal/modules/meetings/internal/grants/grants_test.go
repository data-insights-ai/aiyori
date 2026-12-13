// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grants_test

import (
	"testing"
	"time"

	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/grants"
)

// The tokens survive the way through rho-kit's Connector unchanged.
func TestTokensRoundTripThroughOAuth(t *testing.T) {
	in := meetings.Tokens{Access: "a", Refresh: "r", Expiry: time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)}
	if got := grants.TokensOf(grants.Token(in)); got != in {
		t.Errorf("%+v", got)
	}
}

// The scope Google granted is kept with the tokens and asked for by name.
func TestTheGrantedScopeIsKept(t *testing.T) {
	answer := (&xoauth2.Token{AccessToken: "a"}).WithExtra(map[string]any{"scope": "one two"})
	tokens := grants.TokensOf(answer)
	if tokens.Scope != "one two" || !grants.Granted(tokens, "two") || grants.Granted(tokens, "three") || grants.Granted(meetings.Tokens{}, "one") {
		t.Errorf("%+v", tokens)
	}
}
