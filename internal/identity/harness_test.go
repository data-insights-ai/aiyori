// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
)

// harness is a service on fakes with a clock the test moves.
type harness struct {
	t               *testing.T
	service         *identity.Service
	serviceAccounts *serviceaccounts.Service
	people          *people.Service
	records         *records.Service
	invitations     *invitations.Service
	keys            *keys.Service
	accounts        *accounts.Service
	workspace       *settings.Service
	store           *identitytest.Store
	ceremonies      *identitytest.Ceremonies
	mail            *identitytest.Mailbox
	now             time.Time
	nextKey         int
}

func newHarness(t *testing.T, opts ...identity.Option) *harness {
	t.Helper()
	h := &harness{t: t, store: identitytest.NewStore(), ceremonies: identitytest.NewCeremonies(), mail: identitytest.NewMailbox(),
		now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	service, err := identity.NewService(h.store, h.ceremonies, &identitytest.Authenticator{},
		h.settings(),
		append([]identity.Option{identity.WithClock(func() time.Time { return h.now })}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	service.SetAccountMail(h.mail)
	h.service = service
	h.serviceAccounts = serviceaccounts.New(service, h.store)
	h.people = people.New(service, h.store)
	h.records = records.New(service, h.store)
	h.invitations = invitations.New(service, h.store)
	h.mail.SendWith(func(ctx context.Context) error { return h.invitations.SendMails(ctx, identitytest.InviteMailAttempts) })
	h.keys = keys.New(service, h.store)
	h.accounts = accounts.New(service, h.store)
	h.workspace = settings.New(service, h.store)
	return h
}

// testScopes are the scopes of a contract with one tag.
var testScopes = []string{identity.ScopeIdentityRead, identity.ScopeIdentityWrite, identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite}

func (h *harness) settings() identity.Settings {
	return identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Scopes: testScopes, Limits: identitytest.Limits}
}

func (h *harness) advance(d time.Duration) { h.now = h.now.Add(d) }

// tokenOf takes the token out of an invitation link.
func tokenOf(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil || u.Fragment == "" || !strings.HasSuffix(u.Path, "/join") {
		t.Fatalf("invitation link %q has no token after #", link)
	}
	return u.Fragment
}

// register accepts the invitation link with a new passkey and returns the
// signed-in person and the passkey's credential id.
func (h *harness) register(link, name string) (identity.SignedIn, []byte) {
	h.t.Helper()
	start, err := h.accounts.BeginRegistration(context.Background(), tokenOf(h.t, link), name, "Laptop")
	if err != nil {
		h.t.Fatalf("begin registration: %v", err)
	}
	h.nextKey++
	credentialID := []byte{byte(h.nextKey)}
	answer := identitytest.Answer{
		Challenge: identitytest.Challenge(start.Options), CredentialID: credentialID, Handle: identitytest.Handle(start.Options),
	}
	signedIn, err := h.accounts.FinishRegistration(context.Background(), start.CeremonyID, answer.Encode(), "Firefox")
	if err != nil {
		h.t.Fatalf("finish registration: %v", err)
	}
	return signedIn, credentialID
}

// as returns a context of the caller a session token belongs to.
func (h *harness) as(token string) context.Context {
	h.t.Helper()
	p, err := h.service.Authenticate(context.Background(), token)
	if err != nil {
		h.t.Fatalf("authenticate: %v", err)
	}
	return identity.WithPrincipal(context.Background(), p)
}

// admin bootstraps and registers the first admin.
func (h *harness) admin() identity.SignedIn {
	h.t.Helper()
	invite, err := h.invitations.Bootstrap(context.Background(), "Admin@Example.org", identity.RoleAdmin)
	if err != nil {
		h.t.Fatal(err)
	}
	signedIn, _ := h.register(invite.Link, "Ada Admin")
	return signedIn
}
