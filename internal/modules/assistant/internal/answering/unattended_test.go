// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// hookStore is embedded under a name that does not hide its method Hooks.
type hookStore = assistanttest.Hooks

// policyStore is the hooks' store whose policy read fails once failing.
type policyStore struct {
	*hookStore
	failing bool
}

func (s *policyStore) Policy(ctx context.Context) (hooks.Policy, error) {
	if s.failing {
		return hooks.Policy{}, errors.New("the database is gone")
	}
	return s.hookStore.Policy(ctx)
}

// unattendedRun is a run nobody waits on (a task, a follow-up) whose
// chain the store made while the organization let ada's rule for Ann,
// marked "also unattended", hold there.
func unattendedRun(t *testing.T) (*trustRig, *policyStore, *bytes.Buffer) {
	t.Helper()
	ctx := context.Background()
	ada := uuid.NewV7()
	store := &policyStore{hookStore: assistanttest.NewHooks()}
	allowed := hooks.DefaultPolicy()
	allowed.Unattended = true
	if err := store.SetPolicy(ctx, allowed, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	ann := hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopePerson, OwnerID: ada, Name: "ann", Action: hooks.ActionTrust, Mode: hooks.ModeActive,
		CreatedAt: time.Now(), Targets: []string{"mail:ann@example.com"}, Trust: hooks.Trust{Level: runs.LevelTarget, Unattended: true}}
	if err := store.InsertHook(ctx, ann, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	chain, err := hooks.NewService(hooks.Ports{Store: store}).Chain(ctx, runs.RunScope{AskerID: ada})
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	g := newTrustRig(t, allowed)
	g.r.Chain, g.r.canAsk, g.r.Run.ID = chain, false, uuid.NewV7()
	g.r.Logger = slog.New(slog.NewTextHandler(&log, nil))
	u := g.send("ann@example.com")
	if u.result.IsError || g.ran != 1 {
		t.Fatalf("while the organization allows it: %+v", u)
	}
	return g, store, &log
}

// Once an admin switches unattended rules off, the person's marked rule
// no longer lifts the run's next mail.
func TestAnUnattendedRunWritesUnderTheCurrentPolicy(t *testing.T) {
	g, store, _ := unattendedRun(t)
	if err := store.SetPolicy(context.Background(), hooks.DefaultPolicy(), assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	u := g.send("ann@example.com")
	if !u.result.IsError || g.ran != 1 {
		t.Errorf("after the admin switched it off: %+v, ran %d", u, g.ran)
	}
}

// A policy that cannot be read lifts nothing: the write is refused, does
// not run, and the failure is logged with the run.
func TestAnUnattendedRunRefusesAWriteWhenThePolicyCannotBeRead(t *testing.T) {
	g, store, log := unattendedRun(t)
	store.failing = true
	u := g.send("ann@example.com")
	if !u.result.IsError || g.ran != 1 {
		t.Errorf("with the policy unread: %+v, ran %d", u, g.ran)
	}
	if got := log.String(); !strings.Contains(got, "level=ERROR") || !strings.Contains(got, g.r.Run.ID.String()) {
		t.Errorf("logged %q", got)
	}
}
