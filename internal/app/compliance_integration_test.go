// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	compliancepostgres "github.com/data-insights-ai/aiyori/internal/compliance/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/notify"
	notifypostgres "github.com/data-insights-ai/aiyori/internal/notify/postgres"
)

// Retention, the export and the deletion of an account on a real database,
// as the app login, wired as serve wires them, every module's part
// included: a person's export holds their message; deleting them removes
// their account; the sweep removes what the policy no longer keeps.
func TestRetentionExportAndDeletionInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	now := time.Now()
	w := complianceOn(t, pool, func() time.Time { return now })
	policies, accounts, chats, rooms, posts := w.policies, w.accounts, w.chats, w.parts.Channels, w.parts.Messages
	ada := uuid.NewV7()
	if err := identitypostgres.NewStore(pool).InsertUser(t.Context(), identity.User{
		ID: ada, Kind: identity.KindPerson, DisplayName: "Ada", Email: "ada@example.org", Role: identity.RoleMember,
		Handle: slices.Repeat([]byte(uuid.NewV7().String()[:16]), 2), CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	as := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	general, err := rooms.CreateChannel(as, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	said, err := posts.Post(as, general.ID, chat.NewMessage{Markdown: "hello"})
	if err != nil {
		t.Fatal(err)
	}

	// The first export is in the audit log, so the second holds an entry.
	if _, err := policies.Export(as); err != nil {
		t.Fatal(err)
	}
	export, err := policies.Export(as)
	if err != nil {
		t.Fatal(err)
	}
	parts := partFields{}
	for _, write := range export.Parts {
		write(parts)
	}
	if messages := counted(t, export.Messages); messages != 1 || counted(t, export.Audit) == 0 || parts["agentRuns"] != 0 {
		t.Errorf("export: %d messages, parts %v; want Ada's message and her audit entries", messages, parts)
	}

	admin := identity.WithPrincipal(context.Background(),
		identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	if _, err := policies.DeleteAccount(admin, ada); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.AccountData(context.Background(), ada); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the deleted account resolves: %v", err)
	}

	if _, err := policies.SetPolicy(admin, compliance.Policy{MessageDays: 30, NotificationReadDays: 30, NotificationDays: 30}); err != nil {
		t.Fatal(err)
	}
	// Deleting Ada, the channel's only owner and member, archived it with a
	// system message, which retention removes like any other.
	now = now.Add(40 * compliance.Day)
	swept, err := policies.Sweep(context.Background())
	if err != nil || swept["messages"] != 2 {
		t.Errorf("sweep %+v, %v; want her message and the archive notice", swept, err)
	}
	if left, _ := chats.Bodies(context.Background(), general.ID, []uuid.UUID{said.ID}); len(left) != 0 {
		t.Errorf("the expired message is still there: %v", left)
	}
}

func counted[T any](t *testing.T, seq func(func(T, error) bool)) int {
	t.Helper()
	n := 0
	for _, err := range seq {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	return n
}

// complianceOn wires compliance on pool as serve does, with identity
// writing through the outbox, since erasing emits events, and the modules
// built on the same database.
// complianceWorld is what complianceOn wires.
type complianceWorld struct {
	pool     *pgxbackend.Pool
	policies *compliance.Service
	accounts module.Accounts
	chats    *chat.Service
	parts    module.ChatParts
	audits   *audit.Service
	built    []module.Built
	// tasks are the modules' background tasks, by name, which no test
	// starts unless it runs one; rounds what they log.
	tasks  map[string]func(context.Context) error
	rounds chan slog.Record
}

func complianceOn(t *testing.T, pool *pgxbackend.Pool, now func() time.Time) complianceWorld {
	t.Helper()
	discard := slog.New(slog.DiscardHandler)
	trail := auditing.Config{
		ChainKeys: []kitauditlog.ChainKey{auditing.ChainKey(bytes.Repeat([]byte{3}, 32))},
		CursorKey: bytes.Repeat([]byte{4}, 32), Retention: audit.DefaultRetention,
	}
	audits, err := trail.Service(trail.Log(pool, discard, nil), discard)
	if err != nil {
		t.Fatal(err)
	}
	events := outbox.NewWriter(outbox.Table(pool), nil)
	identityStore := identitypostgres.NewStore(pool, identitypostgres.WithOutbox(events))
	accounts, err := identity.NewService(identityStore, identitytest.NewCeremonies(),
		&identitytest.Authenticator{}, adminSettings(cores.UploadLimits))
	if err != nil {
		t.Fatal(err)
	}
	chatStore := chatpostgres.NewStore(pool, events)
	blobs := membackend.New() // chat's files and the modules' blobs, one store as in serve
	chats, chatParts := cores.Chat(chatStore, accounts, blobs, cores.ChatOptions{Core: []chat.Option{chat.WithAudit(audits), chat.WithWorkspace(accounts)}})
	notifyStore := notifypostgres.NewStore(pool, events)
	conversations := cores.Conversations{Chats: chats, Channels: chatParts.Channels, Reading: chatParts.Reading, Accounts: accounts}
	notifications := notify.NewService(notifyStore, conversations)
	notifyParts := module.NewNotifyParts(notifications, notifyStore)
	core := moduletest.Core(t)
	core.Pool, core.Events, core.Identity, core.Blobs = pool, events, accounts, blobs
	core.Chat, core.ChatParts, core.Audit, core.Message = chats, chatParts, audits, chathttp.ToMessage
	core.IdentityParts = cores.IdentityParts(accounts, identityStore, cores.IdentityOptions{})
	var built []module.Built
	core.Copies = copies{built: &built}
	tasks, rounds := map[string]func(context.Context) error{}, make(chan slog.Record, 16)
	core.Background = func(name string, task func(context.Context) error) { tasks[name] = task }
	core.Logger = slog.New(roundLog(rounds))
	built, err = module.BuildAll(features.List(), &module.Env{}, core)
	if err != nil {
		t.Fatal(err)
	}
	if err := wireCorePorts(coreServices{chat: chats, chatParts: chatParts, chatStore: chatStore, notify: notifications}, built); err != nil {
		t.Fatal(err)
	}
	parts := personalParts(built)
	people := module.NewAccounts(accounts, core.IdentityParts)
	policies := compliance.NewService(compliance.Deps{
		Store: compliancepostgres.NewStore(pool, events), Accounts: people,
		Chats: cores.ChatRecords(chats, chatParts), Notifications: module.NewNotifications(notifications, notifyParts),
		Audit: audits, Parts: parts, Hold: legalHold(built),
	}, compliance.Fixed{RunRetention: 30 * compliance.Day, AuditRetention: audit.DefaultRetention}, compliance.WithClock(now))
	return complianceWorld{pool: pool, policies: policies, accounts: people, chats: chats, parts: chatParts, audits: audits, built: built,
		tasks: tasks, rounds: rounds,
	}
}

// partFields counts what the parts write into an export, by field.
type partFields map[string]int

func (f partFields) Value(name string, _ any) { f[name]++ }

func (f partFields) Items(name string, items iter.Seq2[any, error]) {
	for _, err := range items {
		if err != nil { // the writer has no test to fail: a read error must not count as an item
			panic(fmt.Sprintf("%s: %v", name, err))
		}
		f[name]++
	}
}
