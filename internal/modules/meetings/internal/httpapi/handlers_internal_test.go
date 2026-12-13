// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
)

// The finish hands the tool's whole answer to the sign-in, its issuer
// too, which the sign-in checks against the tool's (RFC 9207).
func TestAFeedsAnswerKeepsItsIssuer(t *testing.T) {
	code, iss, refused := "code", "https://accounts.google.com", "access_denied"
	got := answerOf(api.MeetingSignInAnswer{State: "s", Code: &code, Iss: &iss, Error: &refused})
	if want := (feeds.SignInAnswer{State: "s", Code: code, Iss: iss, Error: refused}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := answerOf(api.MeetingSignInAnswer{State: "s"}); got != (feeds.SignInAnswer{State: "s"}) {
		t.Errorf("without code, issuer or error: %+v", got)
	}
}
