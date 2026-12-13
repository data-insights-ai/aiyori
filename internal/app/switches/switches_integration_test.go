// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package switches_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/switches"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// audits keeps what the service records.
type audits struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (a *audits) Record(_ context.Context, e audit.Entry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
}

// setSwitchScope is the scope the api's middleware gives setSwitch.
const setSwitchScope = "workspace:write"

var list = []module.Module{{Name: "gifs"}, {Name: "holds", AlwaysOn: true}}

// twoProcesses are the api's switches and work's, each on its own login
// to one database; work's listens and rereads as it does in production.
func twoProcesses(t *testing.T) (*pgxbackend.Pool, *switches.Set, *switches.Set) {
	t.Helper()
	pool, name := testdb.New(t)
	logger := slog.New(slog.DiscardHandler)
	here, err := switches.NewSet(pool, list, nil, logger)
	if err != nil {
		t.Fatal(err)
	}
	there, err := switches.NewSet(testdb.Pool(t, name, "aiyori_work"), list, nil, logger)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { _ = there.Listen(ctx) }()
	go func() { _ = there.Keep(time.Hour)(ctx) }()
	return pool, here, there
}

// Only an admin, and an admin's key with the area's admin scope, switches;
// the change is audited with who and which key, and another process
// learns of it through the database's notification.
func TestASwitchIsAuditedAndReachesEveryProcess(t *testing.T) {
	pool, here, there := twoProcesses(t)
	changed := there.Changed()

	kept := &audits{}
	service := switches.NewService(here, kept, outbox.NewWriter(outbox.Table(pool), nil))
	ada := uuid.NewV7()
	as := func(p identity.Principal) context.Context { return identity.WithPrincipal(t.Context(), p) }
	admin := identity.Principal{UserID: ada, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()}
	member := identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember, SessionID: uuid.NewV7(), SignedInAt: time.Now()}
	key := uuid.NewV7()
	narrowKey := identity.Principal{UserID: ada, Role: identity.RoleAdmin, KeyID: key, Scopes: []string{identity.ScopeWorkspaceRead}}.
		ForOperation(setSwitchScope)
	adminKey := identity.Principal{UserID: ada, Role: identity.RoleAdmin, KeyID: key, Scopes: []string{identity.ScopeWorkspaceAdminWrite}}.
		ForOperation(setSwitchScope)
	for who, p := range map[string]identity.Principal{"a member": member, "a key without the admin scope": narrowKey} {
		if _, err := service.Switch(as(p), "gifs", false); !errors.Is(err, identity.ErrForbidden) {
			t.Errorf("%s switches: %v", who, err)
		}
	}
	if _, err := service.Switch(as(admin), "holds", false); !errors.Is(err, switches.ErrAlwaysOn) {
		t.Errorf("holds switched: %v", err)
	}
	st, err := service.Switch(as(adminKey), "gifs", false)
	if err != nil || st.On || st.ChangedAt.IsZero() {
		t.Fatalf("the admin's key: %+v, %v", st, err)
	}
	if len(kept.entries) != 1 {
		t.Fatalf("audited %+v", kept.entries)
	}
	if e := kept.entries[0]; e.Action != audit.SwitchChanged || e.Target != "switches/gifs" || e.Actor != ada || e.KeyID != key || e.Details["on"] != "false" {
		t.Errorf("the audit entry: %+v", e)
	}
	if here.On("gifs") {
		t.Error("the process that switched still has gifs on")
	}
	select {
	case <-changed:
	case <-t.Context().Done():
		t.Fatal("the other process never heard of the change")
	}
	if there.On("gifs") {
		t.Error("the other process still has gifs on")
	}
	if _, err := service.Switch(as(admin), "gifs", true); err != nil || !here.On("gifs") {
		t.Errorf("switched on again: %v", err)
	}
}

// The api and the work role each record, read and forget the queues
// their switches paused.
func TestThePausedQueuesAreRecordedOnEachLogin(t *testing.T) {
	pool, name := testdb.New(t)
	for login, p := range map[string]*pgxbackend.Pool{"api": pool, "work": testdb.Pool(t, name, "aiyori_work")} {
		pauses := switches.QueuePauses(p)
		queue := "imports_" + login
		if err := pauses.Record(t.Context(), queue, "imports"); err != nil {
			t.Fatalf("%s records: %v", login, err)
		}
		if err := pauses.Record(t.Context(), queue, "imports"); err != nil {
			t.Errorf("%s records again: %v", login, err)
		}
		if got, err := pauses.Paused(t.Context()); err != nil || !got[queue] {
			t.Errorf("%s reads %v, %v", login, got, err)
		}
		if err := pauses.Forget(t.Context(), queue); err != nil {
			t.Errorf("%s forgets: %v", login, err)
		}
		if got, err := pauses.Paused(t.Context()); err != nil || got[queue] {
			t.Errorf("%s still has %v, %v", login, got, err)
		}
	}
}
