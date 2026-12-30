// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/orphans"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/triggers"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/workspace"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// world is a channel with an owner, a member and an outsider, a second
// channel only the owner is in, and the workflows module with its runs on
// the fakes, at a clock the test moves.
type world struct {
	t                         *testing.T
	store                     *workflowstest.Store
	defs                      *workflows.Service
	runs                      engine
	orphans                   *orphans.Service
	chat                      *fakeChat
	reminders                 *fakeReminders
	record                    *fakeRecord
	accounts                  *fakeAccounts
	labels                    *fakeLabels
	integrations              *workflowstest.Integrations
	tools                     *fakeTools
	invocations               *fakeInvocations
	outside                   *outsideWorld
	sets                      *fakeDataSets
	audit                     *auditLog
	now                       time.Time
	owner, member, other, bot uuid.UUID
	channel, second           uuid.UUID
	// admin writes workspace workflows; customer is a label on channel
	// and second.
	admin, customer uuid.UUID
	// held are the legal holds in force, which a test sets.
	held records.HeldScope
}

// engine is the runs with what starts them, as the wire joins them.
type engine struct {
	*runs.Service
	*started
}

type started = triggers.Service

// PollClosed is chat's poll.closed, as the wire hears it.
func (e engine) PollClosed(ctx context.Context, channelID, messageID uuid.UUID) error {
	return errors.Join(e.Service.PollClosed(ctx, messageID), e.PollEnded(ctx, channelID, messageID))
}

func engineOn(p runs.Ports) engine {
	r := runs.NewService(p)
	return engine{r, triggers.New(r)}
}

// Round is one round of an api replica.
func (e engine) Round(ctx context.Context) error {
	return errors.Join(e.started.Round(ctx), e.Service.Round(ctx))
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, store: &workflowstest.Store{}, audit: &auditLog{}, reminders: &fakeReminders{}, now: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
		owner: uuid.NewV7(), member: uuid.NewV7(), other: uuid.NewV7(), bot: uuid.NewV7(), channel: uuid.NewV7(), second: uuid.NewV7(),
		admin: uuid.NewV7(), customer: uuid.NewV7(), integrations: &workflowstest.Integrations{}, invocations: &fakeInvocations{}, sets: &fakeDataSets{},
	}
	w.chat = &fakeChat{members: map[uuid.UUID]map[uuid.UUID]chat.Role{
		w.channel: {w.owner: chat.RoleOwner, w.member: chat.RoleMember},
		w.second:  {w.owner: chat.RoleMember},
	}, encrypted: map[uuid.UUID]bool{}, archived: map[uuid.UUID]bool{}, bodies: map[uuid.UUID]string{}, messages: map[uuid.UUID]chat.MessageView{}}
	w.store.Audit, w.tools = w.audit, newTools(func() time.Time { return w.now })
	w.chat.now = func() time.Time { return w.now }
	w.record = &fakeRecord{chat: w.chat}
	w.outside = newOutside(w)
	w.accounts = &fakeAccounts{kinds: map[uuid.UUID]identity.Kind{
		w.owner: identity.KindPerson, w.member: identity.KindPerson, w.other: identity.KindPerson, w.bot: identity.KindAssistant,
	}, disabled: map[uuid.UUID]bool{}}
	w.labels = &fakeLabels{chat: w.chat, on: map[uuid.UUID][]uuid.UUID{w.channel: {w.customer}, w.second: {w.customer}}}
	now := func() time.Time { return w.now }
	w.defs = workflows.NewService(workflows.Ports{
		Store: w.store, Chat: w.chat, Accounts: w.accounts, Audit: w.audit, Now: now,
		Integrations: w.integrations, Connectors: w.tools, DataSets: w.sets,
		Agents:     w.outside.calls,
		Held:       func(context.Context) (records.HeldScope, error) { return w.held, nil },
		Workspaces: workspace.New(workspace.Ports{Store: w.store, Labels: w.labels, Accounts: w.accounts, Now: now}),
	})
	w.runs = engineOn(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Labels: w.labels, Accounts: w.accounts, Audit: w.audit,
		Reminders: w.reminders, Record: w.record, Now: now, Calls: w.integrations, Connectors: w.tools, Trust: w.tools,
		Invocations: w.invocations, OutsideAgents: w.outside, DataSets: w.sets,
	})
	w.orphans = &orphans.Service{Store: w.store, Definitions: w.defs, Runs: w.runs.Service, Chat: w.chat, Now: now}
	return w
}

func (w *world) as(id uuid.UUID) context.Context {
	role := identity.RoleMember
	if id == w.admin {
		role = identity.RoleAdmin
	}
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: role})
}

// create stores an enabled workflow of the channel, owned by the owner.
func (w *world) create(def string) workflows.Workflow {
	w.t.Helper()
	name := "Flow " + uuid.NewV7().String()[24:]
	wf, err := w.defs.Create(w.as(w.owner), workflows.Request{Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: name, Definition: []byte(def)})
	if err != nil {
		w.t.Fatal(err)
	}
	return wf
}

// work runs the enqueued jobs, runs' and retired accounts', as River
// would, until none is left.
func (w *world) work() {
	w.t.Helper()
	for range 100 {
		ids, retired := w.store.Enqueued(), w.store.Retired()
		if len(ids) == 0 && len(retired) == 0 {
			return
		}
		for _, id := range ids {
			if err := w.runs.Advance(context.Background(), id); err != nil {
				w.t.Fatalf("advance %v: %v", id, err)
			}
		}
		for _, r := range retired {
			if err := w.runs.Retire(context.Background(), r.AccountID, r.WorkflowID); err != nil {
				w.t.Fatalf("retire %v: %v", r, err)
			}
		}
	}
	w.t.Fatal("jobs keep coming")
}

func (w *world) run(id uuid.UUID) runs.Detail {
	w.t.Helper()
	d, err := w.runs.Get(w.as(w.owner), id)
	if err != nil {
		w.t.Fatal(err)
	}
	return d
}

// fakeChat answers runs.Chat and workflows.Chat from a table of members.
type fakeChat struct {
	// proposes are the channels that let automation only propose.
	proposes map[uuid.UUID]bool
	mu       sync.Mutex
	// repliesOnly lets nobody post but in threads.
	repliesOnly bool
	members     map[uuid.UUID]map[uuid.UUID]chat.Role
	encrypted   map[uuid.UUID]bool
	// archived are the archived channels.
	archived map[uuid.UUID]bool
	messages map[uuid.UUID]chat.MessageView
	bodies   map[uuid.UUID]string
	posts    []post
	// deletions counts the calls of Deletions.
	deletions int
	// asks are the posted messages' buttons, by message.
	asks map[uuid.UUID]*fakeAsk
	// updateFails are the messages whose buttons or poll cannot change,
	// with the error; a test sets them.
	updateFails map[uuid.UUID]error
	// polls are the posted messages' polls, by message; with adminPolls
	// only admins create polls; now is chat's clock, which a poll's times
	// are checked against.
	polls      map[uuid.UUID]*fakePoll
	adminPolls bool
	now        func() time.Time
	// listing, when set, runs once right after the sender next read a
	// message's answers, as an answer may come meanwhile.
	listing func(messageID uuid.UUID)
	// wakes are the assistants' answers the steps opened.
	wakes []wake.Request
	// canceled are the answers the steps canceled.
	canceled []uuid.UUID
	// cancelFails is what the next CancelAnswer fails with.
	cancelFails error
	// kinds and modes are the channels' kinds (private when absent) and
	// assistant modes.
	kinds map[uuid.UUID]chat.Kind
	modes map[uuid.UUID]chat.AssistantMode
	// reading, when set, runs once right after the next read of a message
	// there is,
	// as an answer may close meanwhile.
	reading func(messageID uuid.UUID)
	// posting, when set, runs once right before the next post or opened
	// answer, as a person may cancel the run meanwhile.
	posting func()
	// asking opens the call of a message that asks an agent outside.
	asking func(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
}

type post struct {
	channel, author, id, root uuid.UUID
	text                      string
	// automation is the mark of a person's own workflow's post.
	automation *chat.Automation
	// run is the workflow run the post names.
	run chat.WorkflowRun
	// files are what a copied webhook's old URL took beside it; persona
	// the display name it posted under.
	files   []uuid.UUID
	persona *chat.Persona
	command *chat.Command
}

func (c *fakeChat) caller(ctx context.Context) uuid.UUID {
	p, _ := identity.PrincipalFrom(ctx)
	return p.UserID
}

func (c *fakeChat) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.ChannelView{}, err
	}
	role, ok := c.members[id][p.UserID]
	// A public channel shows itself to everyone, with no role to who is no
	// member.
	if (!ok && c.kinds[id] != chat.KindPublic) || !p.Reaches(id) {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	v := chat.ChannelView{Role: role, Encrypted: c.encrypted[id]}
	v.ID, v.Kind, v.AssistantMode = id, cmp.Or(c.kinds[id], chat.KindPrivate), c.modes[id]
	if c.archived[id] {
		v.ArchivedAt = new(time.Time{})
	}
	return v, nil
}

// Autonomy is act but in the channels that propose.
func (c *fakeChat) Autonomy(_ context.Context, id uuid.UUID) (identity.Autonomy, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.proposes[id] {
		return identity.AutonomyPropose, nil
	}
	return identity.AutonomyAct, nil
}

func (c *fakeChat) OwnerIDs(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []uuid.UUID
	for id, role := range c.members[channelID] {
		if role == chat.RoleOwner {
			out = append(out, id)
		}
	}
	return out, nil
}

func (c *fakeChat) Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error) {
	c.mu.Lock()
	m, ok := c.messages[id]
	_, member := c.members[m.ChannelID][c.caller(ctx)]
	if !ok || !member {
		c.mu.Unlock()
		return chat.MessageView{}, chat.ErrNotFound
	}
	hook := c.reading
	c.reading = nil
	if p, ok := c.polls[id]; ok {
		m.Interaction = p.view(id)
	} else if a, ok := c.asks[id]; ok {
		m.Interaction = a.view()
	}
	c.mu.Unlock()
	if hook != nil {
		hook(id)
	}
	return m, nil
}

func (c *fakeChat) Bodies(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.members[channelID][c.caller(ctx)]; !member {
		return nil, chat.ErrNotFound
	}
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		if text, ok := c.bodies[id]; ok && c.messages[id].ChannelID == channelID {
			out[id] = text
		}
	}
	return out, nil
}

func (c *fakeChat) CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.repliesOnly && in.ThreadRootID == (uuid.UUID{}) {
		return chat.ErrForbidden
	}
	if _, member := c.members[channelID][c.caller(ctx)]; !member {
		return chat.ErrNotFound
	}
	if c.archived[channelID] {
		return chat.ErrArchived
	}
	return c.root(channelID, in.ThreadRootID)
}

// root refuses a thread whose first message is gone or deleted, as chat does,
// after everything else.
func (c *fakeChat) root(channelID, id uuid.UUID) error {
	if id == (uuid.UUID{}) {
		return nil
	}
	m, ok := c.messages[id]
	if !ok {
		return chat.RootOf(m.Message, chat.ErrNotFound, channelID)
	}
	return chat.RootOf(m.Message, nil, channelID)
}

func (c *fakeChat) Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	c.mu.Lock()
	hook := c.posting
	c.posting = nil
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	// A poll is checked before the post looks for its id, as chat's
	// polls.Prepare is.
	if err := c.preparePoll(ctx, in.Poll); err != nil {
		return chat.MessageView{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	author := c.caller(ctx)
	// A principal limited to channels reaches only those, as chat checks.
	p, err := identity.PrincipalFrom(ctx)
	if _, member := c.members[channelID][author]; !member || err != nil || !p.Reaches(channelID) {
		return chat.MessageView{}, chat.ErrNotFound
	}
	in.ID = cmp.Or(in.ID, uuid.NewV7())
	if in.Once != nil {
		if m, ok := c.messages[in.Once.Posted()]; ok {
			return m, nil
		}
		if in.Once.Posted() != (uuid.UUID{}) {
			return chat.MessageView{}, chat.ErrNotFound // removed since
		}
		if err := in.Once.Note(ctx, in.ID); err != nil {
			return chat.MessageView{}, err
		}
	}
	if m, ok := c.messages[in.ID]; ok {
		return m, nil
	}
	if err := c.root(channelID, in.ThreadRootID); err != nil {
		return chat.MessageView{}, err
	}
	m := chat.MessageView{ID: in.ID, ChannelID: channelID, AuthorID: author, ThreadRootID: in.ThreadRootID, AuthorKind: identity.KindService}
	if in.Automation != nil {
		// A person's own workflow posts as its person.
		m.AuthorKind, m.Automation = identity.KindPerson, in.Automation
	}
	c.messages[in.ID] = m
	c.bodies[in.ID] = in.Markdown
	c.posts = append(c.posts, post{channel: channelID, author: author, id: in.ID, root: in.ThreadRootID, text: in.Markdown, automation: in.Automation,
		files: in.AttachmentIDs, persona: in.Persona, run: in.Run, command: in.Command,
	})
	if in.Asks != nil {
		if err := c.asking(ctx, channelID, in); err != nil {
			delete(c.messages, in.ID)
			c.posts = c.posts[:len(c.posts)-1]
			return chat.MessageView{}, err
		}
	}
	c.opens(in, author)
	return m, nil
}

// opens opens the question or the poll the message in carries.
func (c *fakeChat) opens(in chat.NewMessage, author uuid.UUID) {
	if in.Interaction != nil {
		c.ask(in.ID, author, *in.Interaction)
	}
	if in.Poll != nil {
		c.poll(in.ID, author, *in.Poll)
	}
}

func (c *fakeChat) AddMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.members[channelID][c.caller(ctx)]; !member {
		return chat.Member{}, chat.ErrForbidden
	}
	c.members[channelID][userID] = chat.RoleMember
	return chat.Member{ChannelID: channelID, UserID: userID, Role: chat.RoleMember}, nil
}

func (c *fakeChat) DropMember(_ context.Context, channelID, userID uuid.UUID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, member := c.members[channelID][userID]; !member {
		return chat.ErrNotFound
	}
	delete(c.members[channelID], userID)
	return nil
}

// isMember reports whether userID is a member of channel.
func (c *fakeChat) isMember(channel, userID uuid.UUID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, member := c.members[channel][userID]
	return member
}

// message is a message of a person, with its text.
func (c *fakeChat) message(channel, author uuid.UUID, text string, kind identity.Kind) uuid.UUID {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := uuid.NewV7()
	c.messages[id] = chat.MessageView{ID: id, ChannelID: channel, AuthorID: author, AuthorKind: kind}
	c.bodies[id] = text
	return id
}

func (c *fakeChat) leave(channel, person uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.members[channel], person)
}

func (c *fakeChat) posted() []post {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.posts)
}

// fakeAccounts answers runs.Accounts and workflows.Accounts.
type fakeAccounts struct {
	mu       sync.Mutex
	kinds    map[uuid.UUID]identity.Kind
	disabled map[uuid.UUID]bool
	// erased are the accounts an erasure left, disabled and without address.
	erased map[uuid.UUID]bool
	// admins are the accounts that are admins.
	admins map[uuid.UUID]bool
	guests map[uuid.UUID]bool
	made   []uuid.UUID
	// created runs after an account was made, as another request would
	// meanwhile.
	created func()
	// disableFails, when set, is what disabling an account returns.
	disableFails error
	// fails is how many lookups fail next, as a database that is away.
	fails int
}

func (a *fakeAccounts) PrincipalOf(_ context.Context, userID, _ uuid.UUID) (identity.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fails > 0 {
		a.fails--
		return identity.Principal{}, errors.New("connection lost")
	}
	if a.disabled[userID] {
		return identity.Principal{}, identity.ErrNotFound
	}
	if a.admins[userID] {
		return identity.Principal{UserID: userID, Role: identity.RoleAdmin}, nil
	}
	return identity.Principal{UserID: userID, Role: identity.RoleMember}, nil
}

func (a *fakeAccounts) AccountsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]identity.User, len(ids))
	for i, id := range ids {
		out[i] = identity.User{ID: id, Kind: identity.KindPerson, Email: "someone@example.org"}
		if a.erased[id] {
			out[i].Email = ""
		}
	}
	return out, nil
}

func (a *fakeAccounts) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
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

func (a *fakeAccounts) Guests(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !a.guests[id] }), nil
}

func (a *fakeAccounts) LanguageOf(context.Context, uuid.UUID) (string, error) { return "de", nil }

func (a *fakeAccounts) ActiveOf(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return a.disabled[id] }), nil
}

func (a *fakeAccounts) CreateWorkflowAccount(context.Context, string) (identity.User, error) {
	a.mu.Lock()
	id := uuid.NewV7()
	a.kinds[id] = identity.KindService
	a.made = append(a.made, id)
	created := a.created
	a.mu.Unlock()
	if created != nil {
		created()
	}
	return identity.User{ID: id, Kind: identity.KindService}, nil
}

func (a *fakeAccounts) DisableIntegrationAccount(_ context.Context, id uuid.UUID) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.disableFails != nil {
		return a.disableFails
	}
	a.disabled[id] = true
	return nil
}

func (a *fakeAccounts) disable(id uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.disabled[id] = true
}

func (a *fakeAccounts) enable(id uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.disabled, id)
}

type auditLog struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (l *auditLog) Record(_ context.Context, e audit.Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, e)
}

func (l *auditLog) count(action audit.Action) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, e := range l.entries {
		if e.Action == action {
			n++
		}
	}
	return n
}

func (a *fakeAccounts) isDisabled(id uuid.UUID) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.disabled[id]
}
