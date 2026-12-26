// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

// The engine in memory: the workflows module's definitions and runs on
// the fake store, with chat (enginechat.go) and accounts in memory and a
// clock the test moves, so a module that creates workflows (templates,
// docs/explanation/templates.md) runs what it created as the engine would.

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/triggers"
)

// Engine is the definitions (Workflows) and the runs on Store, Chat,
// People and DataSets, at the time Now, which the test moves (Move).
type Engine struct {
	Store     *Store
	Workflows *workflows.Service
	Chat      *Chat
	People    *People
	// DataSets are what the dataset steps fill, Integrations what keeps a
	// webhook's bodies (Webhook).
	DataSets     *datasets.Service
	Integrations *Integrations
	// Written are the documents the document steps created.
	Written  []documents.NewDocument
	runs     *runs.Service
	triggers *triggers.Service
	mu       sync.Mutex
	now      time.Time
}

// NewEngine is the engine at now.
func NewEngine(now time.Time) *Engine {
	e := &Engine{Store: &Store{}, Integrations: &Integrations{}, now: now}
	e.Chat = &Chat{
		now: e.Now, members: map[uuid.UUID]map[uuid.UUID]chat.Role{}, names: map[uuid.UUID]string{},
		adds: map[[2]uuid.UUID]chat.Member{}, messages: map[uuid.UUID]chat.MessageView{}, archived: map[uuid.UUID]bool{},
		answers: map[uuid.UUID][]chat.InteractionAnswer{},
	}
	e.People = &People{kinds: map[uuid.UUID]identity.Kind{}, admins: map[uuid.UUID]bool{}}
	e.DataSets = datasets.NewService(datasetstest.NewStore(), e.Chat, e.People, discard{}, datasets.WithClock(e.Now), datasets.WithHolds(noHeld{}))
	e.Workflows = workflows.NewService(workflows.Ports{
		Store: e.Store, Chat: e.Chat, Accounts: e.People, Audit: discard{}, Now: e.Now, Held: NoHolds, DataSets: e.DataSets, Integrations: e.Integrations,
	})
	e.runs = runs.NewService(runs.Ports{
		Store: e.Store, Definitions: e.Workflows, Chat: e.Chat, Labels: noLabels{}, Accounts: e.People, Audit: discard{}, Now: e.Now,
		DataSets: e.DataSets, Calls: e.Integrations, Documents: papers{e: e},
	})
	e.DataSets.UseWorkflows(fillers{e})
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

// Webhook posts body to the workflow's URL, as another system does, and
// runs the jobs it enqueued.
func (e *Engine) Webhook(ctx context.Context, workflowID uuid.UUID, body string) error {
	if err := e.triggers.WebhookReceived(ctx, workflowID, e.Integrations.Receive(workflowID, body)); err != nil {
		return err
	}
	return e.Work(ctx)
}

// Command starts a workflow whose trigger is a command, as the caller who
// typed it with text, and runs the jobs it enqueued.
func (e *Engine) Command(ctx context.Context, workflowID uuid.UUID, text string) error {
	if _, err := e.runs.Start(ctx, workflowID, text); err != nil {
		return err
	}
	return e.Work(ctx)
}

// Say posts a person's message, in a thread with root, and runs the jobs
// it enqueued.
func (e *Engine) Say(ctx context.Context, channelID, authorID, root uuid.UUID, text string) (uuid.UUID, error) {
	id := e.Chat.say(channelID, authorID, root, text)
	if err := e.triggers.MessagePosted(ctx, channelID, id); err != nil {
		return id, err
	}
	return id, e.Work(ctx)
}

// say keeps a person's message.
func (c *Chat) say(channelID, authorID, root uuid.UUID, text string) uuid.UUID {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := chat.MessageView{ID: uuid.NewV7(), ChannelID: channelID, AuthorID: authorID, ThreadRootID: root, AuthorKind: identity.KindPerson}
	m.Markdown = text
	c.messages[m.ID] = m
	c.order = append(c.order, m.ID)
	return m.ID
}

// Joined adds a member to the channel, as chat's member.added tells, and
// runs the jobs that enqueued.
func (e *Engine) Joined(ctx context.Context, channelID, userID uuid.UUID) error {
	e.Chat.Join(channelID, userID, chat.RoleMember)
	if err := e.triggers.MemberAdded(ctx, channelID, userID); err != nil {
		return err
	}
	return e.Work(ctx)
}

// Press presses a button of a message as userID, which closes them, and
// runs the jobs that enqueued.
func (e *Engine) Press(ctx context.Context, messageID, userID uuid.UUID) error {
	if err := e.Chat.answer(messageID, userID); err != nil {
		return err
	}
	if err := e.runs.Pressed(ctx, messageID); err != nil {
		return err
	}
	return e.Work(ctx)
}

// answer presses the first button of a message, whose first answer closes
// it.
func (c *Chat) answer(id, userID uuid.UUID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.messages[id]
	if m.Interaction == nil || m.Interaction.Closed() {
		return chat.ErrConflict
	}
	c.closed(id)
	c.answers[id] = append(c.answers[id], chat.InteractionAnswer{MessageID: id, UserID: userID, Action: "a1", AnsweredAt: c.now()})
	return nil
}

// closed closes a message's buttons; the caller holds c.mu.
func (c *Chat) closed(id uuid.UUID) chat.MessageView {
	m := c.messages[id]
	i := *m.Interaction
	i.ClosedAt = new(c.now())
	m.Interaction = &i
	c.messages[id] = m
	return m
}

// papers keeps what document steps create (Engine.Written); no step here
// changes a document.
type papers struct {
	runs.Documents
	e *Engine
}

// CreateDocument implements runs.Documents, once per id.
func (p papers) CreateDocument(_ context.Context, in documents.NewDocument) (documents.Text, documents.Edited, error) {
	p.e.mu.Lock()
	defer p.e.mu.Unlock()
	if !slices.ContainsFunc(p.e.Written, func(d documents.NewDocument) bool { return d.ID == in.ID }) {
		p.e.Written = append(p.e.Written, in)
	}
	out := documents.Text{}
	out.ID, out.ChannelID, out.Title, out.MessageID = in.ID, in.ChannelID, in.Title, uuid.NewV7()
	return out, documents.Edited{InEffect: true}, nil
}

// Deletions implements runs.Chat.
func (c *Chat) Deletions(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[uuid.UUID]bool{}
	for _, id := range ids {
		if m, ok := c.messages[id]; ok {
			out[id] = m.Deleted()
		}
	}
	return out, nil
}

// noHeld: no legal hold keeps a row.
type noHeld struct{}

// HeldScope implements datasets.Holds.
func (noHeld) HeldScope(context.Context) (records.HeldScope, error) { return records.HeldScope{}, nil }

// fillers are the workflows as the data sets they fill ask for them.
type fillers struct{ e *Engine }

// OwnerOf implements datasets.Workflows.
func (f fillers) OwnerOf(ctx context.Context, workflowID uuid.UUID) (uuid.UUID, error) {
	w, err := f.e.Store.Workflow(ctx, workflowID)
	return w.OwnerID, err
}

// NameOf implements datasets.Workflows.
func (f fillers) NameOf(ctx context.Context, workflowID uuid.UUID) (string, error) {
	w, err := f.e.Store.Workflow(ctx, workflowID)
	return w.Name, err
}

// Waits implements datasets.Workflows.
func (f fillers) Waits(ctx context.Context, effectID uuid.UUID) (bool, error) {
	_, err := f.e.Store.RunAtStep(ctx, effectID)
	return err == nil, nil
}

// WriteDecided implements datasets.Workflows.
func (f fillers) WriteDecided(ctx context.Context, effectID uuid.UUID) error {
	return f.e.runs.Decided(ctx, effectID)
}

// OpenDirect implements runs.Chat: one conversation for the same people.
func (c *Chat) OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.ChannelView{}, err
	}
	people, _ := chat.DirectKey(append(slices.Clone(others), p.UserID))
	c.mu.Lock()
	defer c.mu.Unlock()
	return chat.ChannelView{ID: directAmong(c.members, people), Kind: chat.KindDirect, Role: chat.RoleMember}, nil
}

// directAmong is the conversation in members of exactly people, added the
// first time.
func directAmong(members map[uuid.UUID]map[uuid.UUID]chat.Role, people []uuid.UUID) uuid.UUID {
	in := map[uuid.UUID]chat.Role{}
	for _, id := range people {
		in[id] = chat.RoleMember
	}
	for id, m := range members {
		if maps.Equal(m, in) {
			return id
		}
	}
	id := uuid.NewV7()
	members[id] = in
	return id
}
