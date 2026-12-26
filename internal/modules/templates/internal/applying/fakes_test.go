// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// world is a channel with an owner and a member, an admin, and the
// parts' operations as fakes that answer as their modules do.
type world struct {
	t                    *testing.T
	s                    *applying.Service
	templates            *templates.Service
	store                *templatestest.Store
	assistants           *assistants
	channels             *chats
	flows                *flows
	audit                *auditLog
	labels               *labelSet
	invites              *guestList
	sets                 *dataSets
	docs                 *papers
	owner, member, admin uuid.UUID
	channel              uuid.UUID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return newWorldOf(t, definitions.FS)
}

// newWorldOf is a world whose templates are shipped's.
func newWorldOf(t *testing.T, shipped fs.FS) *world {
	t.Helper()
	w := &world{t: t, store: &templatestest.Store{}, audit: &auditLog{},
		owner: uuid.NewV7(), member: uuid.NewV7(), admin: uuid.NewV7(), channel: uuid.NewV7()}
	w.channels = &chats{members: map[uuid.UUID]map[uuid.UUID]chat.Role{
		w.channel: {w.owner: chat.RoleOwner, w.member: chat.RoleMember},
	}}
	w.channels.people = []uuid.UUID{w.owner, w.member, w.admin}
	w.labels = &labelSet{customer: uuid.NewV7(), put: map[uuid.UUID][]uuid.UUID{}}
	w.invites = &guestList{}
	w.sets, w.docs = &dataSets{all: map[uuid.UUID]datasets.View{}}, &papers{all: map[uuid.UUID]documents.NewDocument{}}
	w.assistants = &assistants{all: map[uuid.UUID]assistant.Assistant{}, skills: &skills{}}
	w.flows = &flows{channels: w.channels}
	w.ship(shipped)
	return w
}

// ship makes shipped the templates there are, as a release does.
func (w *world) ship(shipped fs.FS) {
	w.t.Helper()
	tpl, err := templates.NewService(templates.Ports{
		Owners:  templatestest.Owners(w.t, workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}}), skillFormat{}),
		Shipped: shipped, Store: w.store, Audit: w.audit,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.templates = tpl
	w.s = w.storeOf(w.store)
}

// storeOf is the world's service on store.
func (w *world) storeOf(store applying.Store) *applying.Service {
	return applying.NewService(applying.Ports{
		Templates: w.templates, Assistants: w.assistants, Chat: w.channels, Channels: w.channels, NewChannels: w.channels, Labels: w.labels, Invitations: w.invites,
		Workflows: w.flows, DataSets: w.sets, Documents: w.docs, Store: store, Audit: w.audit, Logger: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) },
	})
}

func (w *world) as(id uuid.UUID) context.Context {
	role := identity.RoleMember
	if id == w.admin {
		role = identity.RoleAdmin
	}
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: role})
}

// withKey is id's API key of scopes.
func (w *world) withKey(id uuid.UUID, scopes ...string) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: scopes})
}

// standup is the request of the shipped daily standup in the channel,
// with a new assistant of the caller.
func (w *world) standup() applying.Request {
	return applying.Request{
		TemplateID: "daily-standup", Version: 1,
		Values: map[string]any{
			"channel": w.channel.String(), "days": []any{"mon", "tue", "wed", "thu", "fri"}, "questionsAt": "09:00",
			"summaryAt": "11:00", "timeZone": "Europe/Vienna", "questions": "What blocks you?",
		},
		Assistant: applying.Choice{Owner: assistant.OwnerMe, Provider: "anthropic", Model: "claude-sonnet-5-5"},
	}
}

type skillFormat struct{}

func (skillFormat) CheckSkill(map[string][]byte) error { return nil }

type auditLog struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (a *auditLog) Record(_ context.Context, e audit.Entry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
}

func (a *auditLog) actions() []audit.Action {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []audit.Action
	for _, e := range a.entries {
		out = append(out, e.Action)
	}
	return out
}

func caller(ctx context.Context) identity.Principal {
	p, _ := identity.PrincipalFrom(ctx)
	return p
}

// assistants answers as the assistant module: an admin creates the
// organization's, everyone their own; anthropic has a key.
type assistants struct {
	mu       sync.Mutex
	all      map[uuid.UUID]assistant.Assistant
	disabled []uuid.UUID
	skills   *skills
	// beforeUpdate runs in Update, the first part's of an update.
	beforeUpdate func()
	// created, when set, gives a new assistant its account elsewhere, as
	// the assistant module does in identity.
	created func(uuid.UUID)
}

func (a *assistants) Assistant(ctx context.Context, id uuid.UUID) (assistant.Assistant, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	got, ok := a.all[id]
	p := caller(ctx)
	if !ok || got.OwnerID != nil && *got.OwnerID != p.UserID && !p.ActsAsAdmin() {
		return assistant.Assistant{}, assistant.ErrNotFound
	}
	return got, nil
}

func (a *assistants) CheckNew(ctx context.Context, in assistant.NewAssistant) error {
	if in.Owner == assistant.OwnerOrganization && !caller(ctx).ActsAsAdmin() {
		return assistant.ErrForbidden
	}
	return nil
}

func (a *assistants) Create(ctx context.Context, in assistant.NewAssistant) (assistant.Assistant, error) {
	if err := a.CheckNew(ctx, in); err != nil {
		return assistant.Assistant{}, err
	}
	created := assistant.Assistant{
		ID: uuid.NewV7(), DisplayName: in.DisplayName, Version: 1, Provider: in.Provider, Model: in.Model, Instructions: in.Instructions,
	}
	if in.Owner == assistant.OwnerMe {
		created.OwnerID = new(caller(ctx).UserID)
	}
	a.mu.Lock()
	a.all[created.ID] = created
	a.mu.Unlock()
	if a.created != nil {
		a.created(created.ID)
	}
	return created, nil
}

func (a *assistants) SetDisabled(ctx context.Context, id uuid.UUID, disabled bool) (assistant.Assistant, error) {
	if err := ctx.Err(); err != nil {
		return assistant.Assistant{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if disabled {
		a.disabled = append(a.disabled, id)
	}
	return a.all[id], nil
}

func (a *assistants) Models(context.Context, bool) ([]assistant.ModelOption, error) {
	m := assistant.ModelOption{Keyed: true}
	m.Provider, m.ID = "anthropic", "claude-sonnet-5-5"
	return []assistant.ModelOption{m}, nil
}

func (a *assistants) SkillParts() assistant.SkillParts { return a.skills }

func (a *assistants) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.all)
}

// skills are an assistant's by id; digest is Inspect's, "d1" unless set.
type skills struct {
	digest string
	files  map[uuid.UUID]map[string][]byte
}

func (s *skills) Inspect(context.Context, map[string][]byte) (string, bool, error) {
	return cmp.Or(s.digest, "d1"), true, nil
}
func (*skills) MayCreate(context.Context, uuid.UUID) error { return nil }
func (s *skills) Create(_ context.Context, _ uuid.UUID, files map[string][]byte) (uuid.UUID, string, error) {
	id := uuid.NewV7()
	if s.files == nil {
		s.files = map[uuid.UUID]map[string][]byte{}
	}
	s.files[id] = files
	return id, cmp.Or(s.digest, "d1"), nil
}
func (*skills) Approve(context.Context, uuid.UUID, string) error { return nil }
func (s *skills) Delete(_ context.Context, id uuid.UUID) error {
	delete(s.files, id)
	return nil
}

// chats answers as chat: a member adds others and takes back their
// own add.
type chats struct {
	mu      sync.Mutex
	members map[uuid.UUID]map[uuid.UUID]chat.Role
	adds    map[[2]uuid.UUID]chat.Member
	joins   int64
	removed []uuid.UUID
	// called are the channels' names, topics their topics.
	called, topics map[uuid.UUID]string
	// people are who may be added, names the channels' names taken, made
	// the channels created, discarded and archived what became of them.
	people                    []uuid.UUID
	names                     map[string]bool
	made, discarded, archived []uuid.UUID
	// direct is the direct conversation opened last, of directs.
	direct  uuid.UUID
	directs []uuid.UUID
	// encrypted are the end-to-end encrypted channels.
	encrypted map[uuid.UUID]bool
	// whenRead runs once, after the next read of a channel as its member.
	whenRead func()
}

func (c *chats) role(channel, user uuid.UUID) (chat.Role, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.members[channel][user]
	return r, ok
}

// Channel reads a channel as its member, "general" unless called
// names it otherwise.
func (c *chats) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	role, ok := c.role(id, caller(ctx).UserID)
	if !ok {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if then := c.whenRead; then != nil {
		c.whenRead = nil
		defer then()
	}
	out := chat.ChannelView{ID: id, Name: cmp.Or(c.called[id], "general"), Topic: c.topics[id], Kind: chat.KindPrivate, Role: role, Encrypted: c.encrypted[id]}
	if slices.Contains(c.archived, id) {
		out.ArchivedAt = new(time.Unix(1, 0))
	}
	return out, nil
}

func (c *chats) MembersAmong(_ context.Context, channel uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { _, in := c.role(channel, id); return !in }), nil
}

func (c *chats) MayAddMember(ctx context.Context, channel, user, _ uuid.UUID) (bool, error) {
	if _, ok := c.role(channel, caller(ctx).UserID); !ok {
		return false, chat.ErrNotFound
	}
	if slices.Contains(c.archived, channel) {
		return false, chat.ErrArchived
	}
	_, already := c.role(channel, user)
	return already, nil
}

func (c *chats) AddNewMember(ctx context.Context, channel, user uuid.UUID) (chat.Member, bool, error) {
	already, err := c.MayAddMember(ctx, channel, user, uuid.UUID{})
	if err != nil || already {
		return chat.Member{ChannelID: channel, UserID: user}, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.members[channel][user] = chat.RoleMember
	c.joins++
	m := chat.Member{ChannelID: channel, UserID: user, Role: chat.RoleMember, AddedBy: caller(ctx).UserID, JoinedAt: time.Unix(c.joins, 0)}
	if c.adds == nil {
		c.adds = map[[2]uuid.UUID]chat.Member{}
	}
	c.adds[[2]uuid.UUID{channel, user}] = m
	return m, true, nil
}

// TakeBackAdd answers as chat: only the caller's own add of this very
// membership.
func (c *chats) TakeBackAdd(ctx context.Context, channel, user uuid.UUID, joinedAt time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := c.role(channel, caller(ctx).UserID); !ok {
		return chat.ErrForbidden
	}
	if _, ok := c.role(channel, user); !ok {
		return chat.ErrNotFound
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.adds[[2]uuid.UUID{channel, user}]
	if !ok || m.AddedBy != caller(ctx).UserID || !m.JoinedAt.Equal(joinedAt) {
		return chat.ErrForbidden
	}
	delete(c.members[channel], user)
	delete(c.adds, [2]uuid.UUID{channel, user})
	c.removed = append(c.removed, user)
	return nil
}

var errBroken = errors.New("the store broke")
