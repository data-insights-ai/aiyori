// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

// The engine in memory: the workflows module's definitions and runs on
// the fake store, with chat (enginechat.go) and accounts in memory and a
// clock the test moves, so a module that creates workflows (templates,
// docs/explanation/templates.md) runs what it created as the engine would.

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/triggers"
)

// Engine is the definitions (Workflows) and the runs on Store, Chat and
// People, at the time Now, which the test moves (Move).
type Engine struct {
	Store     *Store
	Workflows *workflows.Service
	Chat      *Chat
	People    *People
	runs      *runs.Service
	triggers  *triggers.Service
	mu        sync.Mutex
	now       time.Time
}

// NewEngine is the engine at now.
func NewEngine(now time.Time) *Engine {
	e := &Engine{Store: &Store{}, now: now}
	e.Chat = &Chat{
		now: e.Now, members: map[uuid.UUID]map[uuid.UUID]chat.Role{},
		adds: map[[2]uuid.UUID]chat.Member{}, messages: map[uuid.UUID]chat.MessageView{},
	}
	e.People = &People{kinds: map[uuid.UUID]identity.Kind{}, admins: map[uuid.UUID]bool{}}
	e.Workflows = workflows.NewService(workflows.Ports{Store: e.Store, Chat: e.Chat, Accounts: e.People, Audit: discard{}, Now: e.Now, Held: NoHolds})
	e.runs = runs.NewService(runs.Ports{
		Store: e.Store, Definitions: e.Workflows, Chat: e.Chat, Labels: noLabels{}, Accounts: e.People, Audit: discard{}, Now: e.Now,
	})
	e.triggers = triggers.New(e.runs)
	return e
}

// Now is the engine's time.
func (e *Engine) Now() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

// Move sets the clock to at, runs the rounds (schedules due, waits that
// ended) and then the jobs they enqueued.
func (e *Engine) Move(ctx context.Context, at time.Time) error {
	e.mu.Lock()
	e.now = at
	e.mu.Unlock()
	if err := errors.Join(e.triggers.Round(ctx), e.runs.Round(ctx)); err != nil {
		return err
	}
	return e.Work(ctx)
}

// AnswerChanged tells the runs that an assistant's answer changed, as
// chat's answer.updated does, and runs the jobs it enqueued.
func (e *Engine) AnswerChanged(ctx context.Context, messageID uuid.UUID) error {
	if err := e.runs.AnswerChanged(ctx, messageID); err != nil {
		return err
	}
	return e.Work(ctx)
}

// Work runs the enqueued jobs, as River would, until none is left.
func (e *Engine) Work(ctx context.Context) error {
	for range 100 {
		ids, retired := e.Store.Enqueued(), e.Store.Retired()
		if len(ids) == 0 && len(retired) == 0 {
			return nil
		}
		for _, id := range ids {
			if err := e.runs.Advance(ctx, id); err != nil {
				return err
			}
		}
		for _, r := range retired {
			if err := e.runs.Retire(ctx, r.AccountID, r.WorkflowID); err != nil {
				return err
			}
		}
	}
	return nil
}

// Runs are a workflow's runs, the newest first.
func (e *Engine) Runs(ctx context.Context, workflowID uuid.UUID) ([]workflows.Run, error) {
	return e.Store.Runs(ctx, workflowID, uuid.UUID{}, uuid.UUID{}, 100)
}

// People are identity's accounts in memory: each one is enabled and
// acts as a member, or an admin.
type People struct {
	mu     sync.Mutex
	kinds  map[uuid.UUID]identity.Kind
	admins map[uuid.UUID]bool
}

// Add records an account of kind, an admin with admin.
func (a *People) Add(id uuid.UUID, kind identity.Kind, admin bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.kinds[id], a.admins[id] = kind, admin
}

// PrincipalOf implements runs.Accounts.
func (a *People) PrincipalOf(_ context.Context, userID, _ uuid.UUID) (identity.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.kinds[userID]; !ok {
		return identity.Principal{}, identity.ErrNotFound
	}
	role := identity.RoleMember
	if a.admins[userID] {
		role = identity.RoleAdmin
	}
	return identity.Principal{UserID: userID, Role: role}, nil
}

// Kinds implements workflows.Accounts.
func (a *People) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[uuid.UUID]identity.Kind{}
	for _, id := range ids {
		if k, ok := a.kinds[id]; ok {
			out[id] = k
		}
	}
	return out, nil
}

// ActiveOf implements workflows.Accounts.
func (a *People) ActiveOf(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { _, ok := a.kinds[id]; return !ok }), nil
}

// CreateWorkflowAccount implements runs.Accounts.
func (a *People) CreateWorkflowAccount(context.Context, string) (identity.User, error) {
	id := uuid.NewV7()
	a.Add(id, identity.KindService, false)
	return identity.User{ID: id, Kind: identity.KindService}, nil
}

// DisableIntegrationAccount implements runs.Accounts.
func (a *People) DisableIntegrationAccount(_ context.Context, id uuid.UUID) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.kinds, id)
	return nil
}

// Guests implements runs.Accounts: nobody is one.
func (*People) Guests(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

// LanguageOf implements runs.Accounts.
func (*People) LanguageOf(context.Context, uuid.UUID) (string, error) { return "en", nil }

type noLabels struct{}

func (noLabels) PlaceLabels(context.Context, uuid.UUID) ([]uuid.UUID, error) { return nil, nil }
func (noLabels) Places(context.Context, uuid.UUID) ([]uuid.UUID, error)      { return nil, nil }

type discard struct{}

func (discard) Record(context.Context, audit.Entry) {}

// AccountsOf implements workflows.Accounts: every account exists, none is
// erased.
func (*People) AccountsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	out := make([]identity.User, len(ids))
	for i, id := range ids {
		out[i] = identity.User{ID: id, Kind: identity.KindPerson, Email: "someone@example.org"}
	}
	return out, nil
}

// Queue records the jobs a postgres store enqueues, runs' and retired
// accounts', for the store's integration tests.
type Queue struct {
	mu      sync.Mutex
	ids     []uuid.UUID
	retired []Retirement
}

// EnqueueTx records runID.
func (q *Queue) EnqueueTx(_ context.Context, _ pgx.Tx, runID uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ids = append(q.ids, runID)
	return nil
}

// Enqueued returns the runs enqueued since it was last asked.
func (q *Queue) Enqueued() []uuid.UUID {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.ids
	q.ids = nil
	return out
}

// RetireTx records the retirement.
func (q *Queue) RetireTx(_ context.Context, _ pgx.Tx, accountID, workflowID uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.retired = append(q.retired, Retirement{AccountID: accountID, WorkflowID: workflowID})
	return nil
}

// Retired returns the accounts whose retirement was enqueued since it
// was last asked.
func (q *Queue) Retired() []Retirement {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.retired
	q.retired = nil
	return out
}

// Retirement is an enqueued retirement: the account, and the workflow
// that keeps it when it has it.
type Retirement struct {
	AccountID, WorkflowID uuid.UUID
}

// Accounts are the accounts of rs.
func Accounts(rs []Retirement) []uuid.UUID {
	out := make([]uuid.UUID, len(rs))
	for i, r := range rs {
		out[i] = r.AccountID
	}
	return out
}

// RequeueTx implements postgres.Queue.
func (q *Queue) RequeueTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error {
	return q.EnqueueTx(ctx, tx, runID)
}
