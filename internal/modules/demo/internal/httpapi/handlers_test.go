// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/demo/internal/httpapi"
)

type visits struct {
	demo  bool
	err   error
	agent string
}

func (v *visits) Demo() bool { return v.demo }

func (v *visits) StartDemoVisit(_ context.Context, userAgent string) (identity.SignedIn, error) {
	v.agent = userAgent
	return identity.SignedIn{Token: "session"}, v.err
}

// signIns answers as identity's adapter would, with a cookie of the token.
type signIns struct{}

func (signIns) UserAgent(context.Context) string { return "Firefox" }

func (signIns) SignedIn(s identity.SignedIn) api.SignedInJSONResponse {
	return api.SignedInJSONResponse{
		Body:    api.User{Kind: api.KindPerson, Role: api.RoleMember, DisplayName: "Visitor"},
		Headers: api.SignedInResponseHeaders{SetCookie: "session=" + s.Token},
	}
}

func start(t *testing.T, v *visits) (api.StartDemoVisitResponseObject, error) {
	t.Helper()
	visit, err := httpapi.NewHandlers(v, signIns{}).StartDemoVisit(context.Background(), api.StartDemoVisitRequestObject{})
	apitest.Answer(t, visit)
	return visit, err
}

// A visit signs the visitor in with identity's cookie and records the
// user agent; outside demo mode it is 404, and identity's refusal (429
// past the limits) reaches the core's mapping as it is.
func TestAVisitSignsInOrIsRefused(t *testing.T) {
	on := &visits{demo: true}
	res, err := start(t, on)
	ok, isOK := res.(api.StartDemoVisit200JSONResponse)
	if err != nil || !isOK || ok.Headers.SetCookie != "session=session" || on.agent != "Firefox" {
		t.Errorf("a visit: %#v, %v, agent %q", res, err, on.agent)
	}
	if _, err := start(t, &visits{}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("outside demo mode: %v", err)
	}
	if _, err := start(t, &visits{demo: true, err: identity.ErrRateLimited}); !errors.Is(err, identity.ErrRateLimited) {
		t.Errorf("past the limits: %v", err)
	}
}
