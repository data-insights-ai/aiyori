// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// An outside tool posts with the token alone: no session, no key, no
// Origin, and a message's room for the body.
func TestAnIncomingWebhookTakesItsTokenAndNothingElse(t *testing.T) {
	t.Parallel()
	accounts := identitytest.NewStore()
	ada := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: "ada@example.org", DisplayName: "Ada",
		Role: identity.RoleMember, CreatedAt: time.Now(),
	}
	if err := accounts.InsertUser(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	app := newTestApp(t, accounts, "dev")
	asAda := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada.ID, Role: ada.Role, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	c, err := app.chatParts.Channels.CreateChannel(asAda, channels.NewChannel{Name: "deploys", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	hook := app.incomingWebhook(t, asAda, c.ID)
	u, err := url.Parse(*hook.Url) // the module's route, as it shows it
	if err != nil {
		t.Fatal(err)
	}
	path := u.Path
	long := `{"markdown":"` + strings.Repeat("a", 39000) + `"}`
	cases := map[string]struct {
		target, header, body string
		want                 int
	}{
		"token in the query":  {path + "?token=" + hook.Secret, "", `{"markdown":"deployed"}`, http.StatusCreated},
		"token in the header": {path, hook.Secret, `{"text":"deployed"}`, http.StatusCreated},
		"a long message":      {path + "?token=" + hook.Secret, "", long, http.StatusCreated},
		"wrong token":         {path + "?token=omh_wrong", "", `{"markdown":"x"}`, http.StatusUnauthorized},
		"no token":            {path, "", `{"markdown":"x"}`, http.StatusUnauthorized},
		"@channel":            {path + "?token=" + hook.Secret, "", `{"markdown":"<@channel> deployed"}`, http.StatusForbidden},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, tc.target, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "https://tool.example")
			if tc.header != "" {
				req.Header.Set("X-Aiyori-Token", tc.header)
			}
			rec := httptest.NewRecorder()
			app.handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("status %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
			if tc.want == http.StatusForbidden && !strings.Contains(rec.Body.String(), "notify a whole channel") {
				t.Errorf("no detail: %s", rec.Body)
			}
		})
	}
}
