// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// gallery is the service with the shipped templates, a store and people.
type gallery struct {
	*templates.Service
	store           *templatestest.Store
	audit           *auditLog
	ada, bob, admin context.Context
	adaID           uuid.UUID
}

type auditLog struct{ actions []audit.Action }

func (a *auditLog) Record(_ context.Context, e audit.Entry) { a.actions = append(a.actions, e.Action) }

func newGallery(t *testing.T) *gallery {
	t.Helper()
	g := &gallery{store: &templatestest.Store{}, audit: &auditLog{}, adaID: uuid.NewV7()}
	person := func(id uuid.UUID, role identity.Role) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role})
	}
	g.ada, g.bob, g.admin = person(g.adaID, identity.RoleMember), person(uuid.NewV7(), identity.RoleMember), person(uuid.NewV7(), identity.RoleAdmin)
	s, err := templates.NewService(templates.Ports{
		Owners:  templatestest.Owners(t, workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}}), skills{}),
		Shipped: definitions.FS, Store: g.store, Audit: g.audit,
	})
	if err != nil {
		t.Fatal(err)
	}
	g.Service = s
	return g
}

func (g *gallery) create(t *testing.T, ctx context.Context, scope templates.Scope) templates.Template {
	t.Helper()
	tpl, err := g.Create(ctx, scope, []byte(standup(t)))
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}

// seen are the written templates ctx's caller sees.
func (g *gallery) seen(t *testing.T, ctx context.Context) []string {
	t.Helper()
	list, _, _, err := g.List(ctx, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, tpl := range list {
		if tpl.Source == templates.SourceWritten {
			ids = append(ids, tpl.ID)
		}
	}
	return ids
}

// A person's template is theirs alone, a workspace's everyone's but the
// guests'.
func TestWhoSeesAWrittenTemplate(t *testing.T) {
	g := newGallery(t)
	own, all := g.create(t, g.ada, templates.ScopePerson), g.create(t, g.ada, templates.ScopeWorkspace)
	guest := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleGuest})
	for name, c := range map[string]struct {
		ctx  context.Context
		want []string
	}{"the author": {g.ada, []string{all.ID, own.ID}}, "another": {g.bob, []string{all.ID}}, "an admin": {g.admin, []string{all.ID}}, "a guest": {guest, nil}} {
		if got := g.seen(t, c.ctx); !slices.Equal(got, c.want) {
			t.Errorf("%s sees %v, not %v", name, got, c.want)
		}
	}
	if _, err := g.Get(g.admin, own.ID); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("an admin reads a person's: %v", err)
	}
	_, _, err := g.Definition(g.bob, own.ID)
	if !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("another applies a person's: %v", err)
	}
	if _, source, err := g.Definition(g.bob, all.ID); err != nil || source != templates.SourceWritten {
		t.Errorf("another applies the workspace's: %s %v", source, err)
	}
	if _, err := g.Create(guest, templates.ScopePerson, []byte(standup(t))); !errors.Is(err, templates.ErrForbidden) {
		t.Errorf("a guest writes one: %v", err)
	}
}

// A change names the version it was made on, is checked and counts one up
// whatever the definition says.
func TestChangingAWrittenTemplate(t *testing.T) {
	g := newGallery(t)
	tpl := g.create(t, g.ada, templates.ScopeWorkspace)
	raw := []byte(strings.Replace(standup(t), `"version":1`, `"version":7`, 1))
	next, err := g.Update(g.ada, tpl.ID, 1, "", raw)
	if err != nil || next.Version != 2 || !strings.Contains(string(next.Definition), `"version":2`) {
		t.Fatalf("updated to %d, %v", next.Version, err)
	}
	for _, version := range []int{1, 3} {
		if _, err := g.Update(g.ada, tpl.ID, version, "", raw); !errors.Is(err, templates.ErrVersion) {
			t.Errorf("version %d: %v", version, err)
		}
	}
	nul := []byte(strings.Replace(standup(t), "Posts", "\\u0000", 1))
	if _, err := g.Update(g.ada, tpl.ID, 2, "", nul); string(nul) == standup(t) || !errors.Is(err, templates.ErrInvalidInput) {
		t.Errorf("a character the database does not keep: %v", err)
	}
	if _, err := g.Update(g.ada, tpl.ID, 2, "", []byte(`{"id":"x"}`)); !errors.Is(err, templates.ErrInvalidInput) {
		t.Errorf("a broken definition: %v", err)
	}
	if _, err := g.Update(g.bob, tpl.ID, 2, "", raw); !errors.Is(err, templates.ErrForbidden) {
		t.Errorf("another member: %v", err)
	}
	if _, err := g.Update(g.admin, tpl.ID, 2, "", raw); err != nil {
		t.Errorf("an admin: %v", err)
	}
	if _, err := g.Update(g.admin, tpl.ID, 3, templates.ScopePerson, raw); !errors.Is(err, templates.ErrForbidden) {
		t.Errorf("an admin hides another's: %v", err)
	}
	if _, err := g.Update(g.ada, "daily-standup", 1, "", raw); !errors.Is(err, templates.ErrForbidden) {
		t.Errorf("a shipped one: %v", err)
	}
	if err := g.Delete(g.bob, tpl.ID); !errors.Is(err, templates.ErrForbidden) {
		t.Errorf("another deletes it: %v", err)
	}
	if err := g.Delete(g.admin, tpl.ID); err != nil {
		t.Errorf("an admin deletes it: %v", err)
	}
	want := []audit.Action{audit.AssistantTemplateCreated, audit.AssistantTemplateChanged, audit.AssistantTemplateChanged, audit.AssistantTemplateDeleted}
	if !slices.Equal(g.audit.actions, want) {
		t.Errorf("audited %v", g.audit.actions)
	}
}

// Everyone hears of a workspace's template and of one that was, its
// author alone of a person's.
func TestWhoHearsOfAWrittenTemplate(t *testing.T) {
	g := newGallery(t)
	tpl := g.create(t, g.ada, templates.ScopePerson)
	for i, scope := range []templates.Scope{templates.ScopeWorkspace, templates.ScopePerson, templates.ScopePerson} {
		if _, err := g.Update(g.ada, tpl.ID, i+1, scope, []byte(standup(t))); err != nil {
			t.Fatal(err)
		}
	}
	mine := identity.UserTopic(g.adaID)
	var topics []string
	for _, ev := range g.store.Changes() {
		topics = append(topics, ev.Topic())
	}
	if want := []string{mine, identity.DirectoryTopic, identity.DirectoryTopic, mine}; !slices.Equal(topics, want) {
		t.Errorf("told %v", topics)
	}
}

// policy is the default with change made to it, set by the admin.
func (g *gallery) policy(t *testing.T, change func(*templates.Policy)) {
	t.Helper()
	p, _, err := g.Policy(g.admin)
	if err != nil {
		t.Fatal(err)
	}
	change(&p)
	if _, _, err := g.SetPolicy(g.admin, p); err != nil {
		t.Fatal(err)
	}
}

// Each narrowing keeps members out and lets admins on.
func TestThePolicyNarrowsWhoAppliesAndWrites(t *testing.T) {
	writes := func(scope templates.Scope) func(*gallery, context.Context) error {
		return func(g *gallery, ctx context.Context) error {
			_, err := g.Create(ctx, scope, []byte(standup(t)))
			return err
		}
	}
	for name, c := range map[string]struct {
		change func(*templates.Policy)
		do     func(*gallery, context.Context) error
	}{
		"applying": {func(p *templates.Policy) { p.Apply = templates.Admins }, func(g *gallery, ctx context.Context) error {
			_, _, err := g.Definition(ctx, "daily-standup")
			return err
		}},
		"writing for oneself":       {func(p *templates.Policy) { p.WritePerson = templates.Admins }, writes(templates.ScopePerson)},
		"writing for the workspace": {func(p *templates.Policy) { p.WriteWorkspace = templates.Admins }, writes(templates.ScopeWorkspace)},
	} {
		g := newGallery(t)
		if err := c.do(g, g.ada); err != nil {
			t.Errorf("%s by default: %v", name, err)
		}
		g.policy(t, c.change)
		if err := c.do(g, g.ada); !errors.Is(err, templates.ErrForbidden) {
			t.Errorf("%s by a member: %v", name, err)
		}
		if err := c.do(g, g.admin); err != nil {
			t.Errorf("%s by an admin: %v", name, err)
		}
	}
}

func TestAHiddenShippedTemplateIsOfferedToNobody(t *testing.T) {
	g := newGallery(t)
	g.policy(t, func(p *templates.Policy) { p.Hidden = []string{"daily-standup"} })
	list, _, _, err := g.List(g.admin, nil, 0)
	if err != nil || slices.ContainsFunc(list, func(t templates.Template) bool { return t.ID == "daily-standup" }) || len(list) == 0 {
		t.Errorf("listed %d, %v", len(list), err)
	}
	if _, err := g.Get(g.ada, "daily-standup"); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("read: %v", err)
	}
	if _, _, err := g.Definition(g.admin, "daily-standup"); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("applied: %v", err)
	}
	g.policy(t, func(p *templates.Policy) { p.Hidden = nil })
	p, _, err := g.Policy(g.admin)
	if err != nil || p.Hidden == nil || len(p.Hidden) > 0 {
		t.Errorf("hiding nothing: %#v, %v", p.Hidden, err)
	}
	// One an earlier release shipped and an admin hid is hidden no longer.
	p.Hidden, p.Version = []string{"gone", "daily-standup"}, p.Version+1
	if err := g.store.SetPolicy(t.Context(), p, p.Version-1, templates.ChangedEvent{}); err != nil {
		t.Fatal(err)
	}
	g.policy(t, func(p *templates.Policy) {
		if !slices.Equal(p.Hidden, []string{"daily-standup"}) {
			t.Errorf("hidden %v", p.Hidden)
		}
	})
	if _, shipped, err := g.Policy(g.admin); err != nil || len(shipped) != len(list)+1 {
		t.Errorf("the policy lists %d, %v", len(shipped), err)
	}
}

// Each limit holds at its value and refuses one past it.
func TestTheLimitsOfWrittenTemplates(t *testing.T) {
	size := len(standup(t))
	for name, c := range map[string]struct {
		limit func(*templates.Limits) *int
		value int
		scope templates.Scope
		first error // of the first template, at a limit one lower
	}{
		"per person":    {func(l *templates.Limits) *int { return &l.PerPerson }, 1, templates.ScopePerson, nil},
		"the workspace": {func(l *templates.Limits) *int { return &l.Workspace }, 1, templates.ScopeWorkspace, nil},
		"the size":      {func(l *templates.Limits) *int { return &l.DefinitionBytes }, size, templates.ScopePerson, templates.ErrInvalidInput},
		"the parts":     {func(l *templates.Limits) *int { return &l.Parts }, 3, templates.ScopePerson, templates.ErrInvalidInput},
	} {
		g := newGallery(t)
		g.policy(t, func(p *templates.Policy) { *c.limit(&p.Limits) = c.value })
		if _, err := g.Create(g.ada, c.scope, []byte(standup(t))); err != nil {
			t.Errorf("%s at its value %d: %v", name, c.value, err)
		}
		if c.first == nil {
			if _, err := g.Create(g.ada, c.scope, []byte(standup(t))); !errors.Is(err, templates.ErrLimit) {
				t.Errorf("%s, one past it: %v", name, err)
			}
			continue
		}
		g.policy(t, func(p *templates.Policy) { *c.limit(&p.Limits) = c.value - 1 })
		if _, err := g.Create(g.ada, c.scope, []byte(standup(t))); !errors.Is(err, c.first) {
			t.Errorf("%s, one past it: %v", name, err)
		}
	}
}

func TestPublishingCountsForTheWorkspace(t *testing.T) {
	g := newGallery(t)
	g.create(t, g.ada, templates.ScopeWorkspace)
	own := g.create(t, g.ada, templates.ScopePerson)
	g.policy(t, func(p *templates.Policy) { p.Limits.Workspace = 1 })
	if _, err := g.Update(g.ada, own.ID, 1, templates.ScopeWorkspace, []byte(standup(t))); !errors.Is(err, templates.ErrLimit) {
		t.Errorf("published past the limit: %v", err)
	}
}

// The policy is the admins', names the version it replaces and takes
// nothing outside its bounds.
func TestSettingThePolicy(t *testing.T) {
	g := newGallery(t)
	if _, _, err := g.Policy(g.ada); !errors.Is(err, templates.ErrForbidden) {
		t.Errorf("a member reads it: %v", err)
	}
	if _, _, err := g.SetPolicy(g.ada, templates.DefaultPolicy()); !errors.Is(err, templates.ErrForbidden) {
		t.Errorf("a member sets it: %v", err)
	}
	for i, change := range []func(*templates.Policy){
		func(p *templates.Policy) { p.Apply = "nobody" }, func(p *templates.Policy) { p.Hidden = []string{"nothing"} },
		func(p *templates.Policy) { p.Limits.PerPerson = 0 }, func(p *templates.Policy) { p.Limits.Workspace = templates.Ceilings.Workspace + 1 },
		func(p *templates.Policy) { p.Limits.Channels = templates.Ceilings.Channels + 1 }, func(p *templates.Policy) { p.Limits.Parts = 31 },
	} {
		p := templates.DefaultPolicy()
		change(&p)
		if _, _, err := g.SetPolicy(g.admin, p); !errors.Is(err, templates.ErrInvalidInput) {
			t.Errorf("change %d: %v", i, err)
		}
	}
	g.policy(t, func(*templates.Policy) {})
	if _, _, err := g.SetPolicy(g.admin, templates.DefaultPolicy()); !errors.Is(err, templates.ErrVersion) {
		t.Errorf("an old version: %v", err)
	}
	if !slices.Equal(g.audit.actions, []audit.Action{audit.AssistantTemplatePolicyUpdated}) {
		t.Errorf("audited %v", g.audit.actions)
	}
}

// The written templates come a page at a time after the shipped ones.
func TestTheGalleryIsPaged(t *testing.T) {
	g := newGallery(t)
	for range 3 {
		g.create(t, g.ada, templates.ScopePerson)
	}
	first, viewer, next, err := g.List(g.ada, nil, 2)
	if err != nil || next == "" || viewer != (templates.Viewer{MayApply: true, MayWritePerson: true, MayWriteWorkspace: true}) {
		t.Fatalf("the first page: %q %+v %v", next, viewer, err)
	}
	rest, _, last, err := g.List(g.ada, &next, 2)
	if err != nil || last != "" || len(rest) != 1 || rest[0].Source != templates.SourceWritten || first[0].Source != templates.SourceShipped {
		t.Errorf("the rest: %+v %q %v", rest, last, err)
	}
}

// A template written with a kind this release does not know is not applied.
func TestAWrittenTemplateIsCheckedBeforeItIsApplied(t *testing.T) {
	g := newGallery(t)
	old := templates.Written{ID: uuid.NewV7(), Scope: templates.ScopeWorkspace, AuthorID: g.adaID, Version: 1,
		Definition: []byte(strings.Replace(standup(t), `"kind":"schedule"`, `"kind":"gone"`, 1))}
	if err := g.store.InsertWritten(t.Context(), old, templates.DefaultLimits, templates.ChangedEvent{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.Definition(g.ada, old.ID.String()); !errors.Is(err, templates.ErrInvalidInput) {
		t.Errorf("got %v", err)
	}
}
