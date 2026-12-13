// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	idpeople "github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// harness is the service on the real identity service with fakes below.
type harness struct {
	t          *testing.T
	accounts   *identitytest.Store
	identities module.Accounts
	store      *assistanttest.Store
	audit      audittest.Recorder
	menus      menus
	service    *assistant.Service
	runs       *assistanttest.Runs
	bills      *billing.Service
	billStore  *assistanttest.BillingStore
	// chats answers billing's questions about channels, once a test has it.
	chats *chat.Service
}

func (h *harness) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	return h.chats.Channel(ctx, id)
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, accounts: identitytest.NewStore()}
	identities, err := identity.NewService(h.accounts, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		identity.Settings{
			PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Limits: identitytest.Limits,
			Scopes: []string{identity.ScopeAssistantRead, identity.ScopeAssistantWrite, identity.ScopeAssistantAdminRead, identity.ScopeAssistantAdminWrite},
		},
		// As in internal/app: a disabled assistant leaves the menus.
		identity.WithAccessEnded(func(ctx context.Context, id uuid.UUID) { h.service.AccessEnded(ctx, id) }))
	if err != nil {
		t.Fatal(err)
	}
	h.identities = module.NewAccounts(identities, module.IdentityParts{
		ServiceAccounts: serviceaccounts.New(identities, h.accounts), People: idpeople.New(identities, h.accounts),
	})
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	h.store = assistanttest.NewStore()
	h.runs = assistanttest.NewRuns()
	h.bills, h.billStore = assistanttest.NewBilling(h.runs, h, func() time.Time { return now }, assistanttest.Fallback)
	h.service = assistant.NewService(h.store, h.identities, assistanttest.TestModels, h.bills,
		assistant.WithClock(func() time.Time { return now }), assistant.WithAudit(&h.audit), assistant.WithMenus(&h.menus))
	return h
}

// account adds an account of kind and role and returns its session context.
func (h *harness) account(kind identity.Kind, role identity.Role) (context.Context, uuid.UUID) {
	h.t.Helper()
	u := identity.User{ID: uuid.NewV7(), Kind: kind, DisplayName: "someone", Role: role, Handle: handle(uuid.NewV7())}
	if err := h.accounts.InsertUser(h.t.Context(), u); err != nil {
		h.t.Fatal(err)
	}
	return identity.WithPrincipal(h.t.Context(), identity.Principal{UserID: u.ID, Role: role, SessionID: uuid.NewV7()}), u.ID
}

func (h *harness) admin() context.Context {
	ctx, _ := h.account(identity.KindPerson, identity.RoleAdmin)
	return ctx
}

func (h *harness) member() (context.Context, uuid.UUID) {
	return h.account(identity.KindPerson, identity.RoleMember)
}

// viaKey is ctx as an API key of the same account with scopes, in an
// operation of the first of them, as the API's scopes middleware puts it.
func viaKey(ctx context.Context, scopes ...string) context.Context {
	p, _ := identity.PrincipalFrom(ctx)
	p.SessionID, p.KeyID, p.Scopes = uuid.UUID{}, uuid.NewV7(), scopes
	return identity.WithPrincipal(ctx, p.ForOperation(scopes[0]))
}

func (h *harness) create(ctx context.Context, owner assistant.Owner, name string) assistant.Assistant {
	h.t.Helper()
	in := sonnet(owner, name)
	in.Instructions = "Be brief."
	a, err := h.service.Create(ctx, in)
	if err != nil {
		h.t.Fatalf("create %s: %v", name, err)
	}
	return a
}

// sonnet asks for an assistant on Claude Sonnet.
func sonnet(owner assistant.Owner, name string) assistant.NewAssistant {
	return assistant.NewAssistant{DisplayName: name, Owner: owner, Provider: "anthropic", Model: "claude-sonnet-5-5"}
}

func handle(id uuid.UUID) []byte { return append(id[:], id[:]...) }

// menus counts how often browsers were told to refetch their menus.
type menus struct{ changed atomic.Int32 }

func (m *menus) CommandsChanged(context.Context) error {
	m.changed.Add(1)
	return nil
}

// promptOf is the conversation a call sends, its parts one per line.
func promptOf(c runs.Call) string {
	texts := make([]string, len(c.Messages))
	for i, m := range c.Messages {
		texts[i] = m.Text
	}
	return strings.Join(texts, "\n")
}
