// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// setPolicy stores the policy as change leaves it, as the admin, from
// the version stored.
func (w world) setPolicy(t *testing.T, change func(*workflows.Policy)) workflows.Policy {
	t.Helper()
	p, err := w.s.Policy(w.as(w.admin))
	if err != nil {
		t.Fatal(err)
	}
	change(&p)
	got, err := w.s.SetPolicy(w.as(w.admin), p)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// key is a context of an API key of id as an admin (role), with scopes,
// limited to channels when they are given, for the operation of scope op.
func key(id uuid.UUID, op string, scopes []string, channels ...uuid.UUID) context.Context {
	p := identity.Principal{UserID: id, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: scopes, Channels: channels}
	return identity.WithPrincipal(context.Background(), p.ForOperation(op))
}

// adminScopes are an admin key's scopes for the workflows.
var adminScopes = []string{
	identity.ScopeWorkflowRead, identity.ScopeWorkflowWrite, identity.ScopeWorkflowAdminRead, identity.ScopeWorkflowAdminWrite,
}

// Until an admin sets one, the policy is the default, which narrows
// nothing; admins alone change it, from the version they read.
func TestAdminsSetThePolicyFromTheVersionTheyRead(t *testing.T) {
	w := newWorld(t)
	read, err := w.s.Policy(w.as(w.admin))
	if err != nil || read.Version != 0 || read.Creators != workflows.CreatorsManagers || read.StepKinds != nil ||
		read.Limits != workflows.DefaultLimits || read.RetentionDays != 0 {
		t.Fatalf("default %+v, %v", read, err)
	}
	read.RetentionDays = 30
	_, err = w.s.SetPolicy(w.as(w.owner), read)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a channel's owner set it: %v", err)
	}
	set, err := w.s.SetPolicy(w.as(w.admin), read)
	if err != nil || set.Version != 1 || set.UpdatedBy != w.admin || set.RetentionDays != 30 {
		t.Fatalf("set %+v, %v", set, err)
	}
	_, err = w.s.SetPolicy(w.as(w.admin), read)
	if !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("from a version no longer stored: %v", err)
	}
	actions := w.audit.actions()
	if !slices.Contains(actions, audit.WorkflowPolicyUpdated) {
		t.Errorf("audited %v", actions)
	}
}

// Only an admin reads and sets the policy, with a key only with the
// workflows' admin scopes and not limited to channels: a member, a
// guest, a limited key and an admin's key without the admin scope are
// refused.
func TestOnlyAdminsReadAndSetThePolicy(t *testing.T) {
	w := newWorld(t)
	guest := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleGuest})
	readers := map[string]context.Context{
		"a member":                  w.as(w.member),
		"a guest":                   guest,
		"a key limited to channels": key(w.admin, identity.ScopeWorkflowRead, adminScopes, w.channel),
		"a key without admin-read":  key(w.admin, identity.ScopeWorkflowRead, []string{identity.ScopeWorkflowRead}),
	}
	for name, ctx := range readers {
		_, err := w.s.Policy(ctx)
		if !errors.Is(err, workflows.ErrForbidden) {
			t.Errorf("%s read it: %v", name, err)
		}
	}
	writers := map[string]context.Context{
		"a member":                  w.as(w.member),
		"a guest":                   guest,
		"a key limited to channels": key(w.admin, identity.ScopeWorkflowWrite, adminScopes, w.channel),
		"a key without admin-write": key(w.admin, identity.ScopeWorkflowWrite, []string{identity.ScopeWorkflowWrite}),
	}
	for name, ctx := range writers {
		_, err := w.s.SetPolicy(ctx, workflows.DefaultPolicy())
		if !errors.Is(err, workflows.ErrForbidden) {
			t.Errorf("%s set it: %v", name, err)
		}
	}
	_, err := w.s.Policy(key(w.admin, identity.ScopeWorkflowRead, adminScopes))
	if err != nil {
		t.Errorf("an admin's key with admin-read: %v", err)
	}
}

// A change by an admin's key is audited with the key, as every change of
// a workflow is.
func TestAPolicyChangeIsAuditedWithItsKey(t *testing.T) {
	w := newWorld(t)
	ctx := key(w.admin, identity.ScopeWorkflowWrite, adminScopes)
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.s.SetPolicy(ctx, workflows.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	entries := w.audit.of(audit.WorkflowPolicyUpdated)
	if len(entries) != 1 || entries[0].KeyID != p.KeyID || entries[0].Actor != w.admin || entries[0].Details["version"] != "1" {
		t.Errorf("audited %+v", entries)
	}
}

// A policy is refused past the operator's ceilings, for a step kind the
// catalog does not know and for creators it does not name.
func TestAPolicyStaysWithinTheCeilingsAndTheCatalog(t *testing.T) {
	w := newWorld(t)
	p := workflows.DefaultPolicy()
	p.Creators = "everyone"
	p.StepKinds = []string{"post", "teleport"}
	p.Limits.RunsPerHour = workflows.DefaultCeilings.RunsPerHour + 1
	p.Limits.RunsAtOnce = 0
	p.RetentionDays = -1
	_, err := w.s.SetPolicy(w.as(w.admin), p)
	var invalid *workflows.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("set: %v", err)
	}
	var paths []string
	for _, pr := range invalid.Problems {
		paths = append(paths, pr.Path)
	}
	want := []string{"/creators", "/stepKinds/1", "/limits/runsPerHour", "/limits/runsAtOnce", "/retentionDays"}
	if !slices.Equal(paths, want) {
		t.Errorf("problems at %v; want %v", paths, want)
	}
}

// Effective holds every limit to its ceiling, also one set before the
// operator lowered it.
func TestTheLimitsCountAsAtMostTheirCeilings(t *testing.T) {
	w := newWorld(t)
	w.setPolicy(t, func(p *workflows.Policy) { p.Limits.RunsPerHour = 500 })
	low := workflows.DefaultCeilings
	low.RunsPerHour = 200
	s := workflows.NewService(workflows.Ports{Store: w.store, Audit: w.audit, Ceilings: low})
	got, err := s.Effective(w.as(w.member))
	if err != nil || got.Limits.RunsPerHour != 200 || got.Limits.RunsAtOnce != workflows.DefaultLimits.RunsAtOnce {
		t.Errorf("effective %+v, %v", got.Limits, err)
	}
}

// With creators admins, a channel's owner may no longer create a
// workflow, write a version or enable one, but still rename, disable and
// delete it; an admin still may.
func TestAPolicyOfAdminsLeavesChannelOwnersTheirWorkflowsToStop(t *testing.T) {
	w := newWorld(t)
	wf, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	w.setPolicy(t, func(p *workflows.Policy) { p.Creators = workflows.CreatorsAdmins })
	other := w.request(w.welcome())
	other.Name = "Other"
	_, err = w.s.Create(w.as(w.owner), other)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a channel's owner created one: %v", err)
	}
	write := workflows.Change{Version: wf.Version, Definition: []byte(w.welcome())}
	_, err = w.s.Update(w.as(w.owner), wf.ID, write)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a channel's owner wrote a version: %v", err)
	}
	off := false
	wf, err = w.s.Update(w.as(w.owner), wf.ID, workflows.Change{Version: wf.Version, Enabled: &off})
	if err != nil {
		t.Fatalf("a channel's owner disabled it: %v", err)
	}
	on := true
	_, err = w.s.Update(w.as(w.owner), wf.ID, workflows.Change{Version: wf.Version, Enabled: &on})
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a channel's owner enabled it: %v", err)
	}
	_, err = w.s.Create(w.as(w.admin), other)
	if err != nil {
		t.Errorf("an admin created one: %v", err)
	}
}

// With creators admins, an admin creates through a key only with the
// workflows' admin-write scope and not limited to channels: a channel's
// owner who is an admin is refused with a limited key or one without
// that scope, and passes with one that has it.
func TestAPolicyOfAdminsHoldsAnAdminsKeyToItsScopes(t *testing.T) {
	w := newWorld(t)
	w.setPolicy(t, func(p *workflows.Policy) { p.Creators = workflows.CreatorsAdmins })
	refused := map[string]context.Context{
		"limited to channels": key(w.owner, identity.ScopeWorkflowWrite, adminScopes, w.channel),
		"without admin-write": key(w.owner, identity.ScopeWorkflowWrite, []string{identity.ScopeWorkflowWrite}),
	}
	for name, ctx := range refused {
		_, err := w.s.Create(ctx, w.request(w.welcome()))
		if !errors.Is(err, workflows.ErrForbidden) {
			t.Errorf("a key %s created one: %v", name, err)
		}
	}
	_, err := w.s.Create(key(w.owner, identity.ScopeWorkflowWrite, adminScopes), w.request(w.welcome()))
	if err != nil {
		t.Errorf("a key with admin-write: %v", err)
	}
}

// A step of a kind the policy does not allow is a problem of the
// definition; validation says what is allowed, and the channel holds the
// policy's workflows at most.
func TestThePolicyNarrowsStepKindsAndWorkflowsPerChannel(t *testing.T) {
	w := newWorld(t)
	w.setPolicy(t, func(p *workflows.Policy) {
		p.StepKinds = []string{"assistant"}
		p.Limits.WorkflowsPerChannel = 1
	})
	v, err := w.s.Validate(w.as(w.owner), w.request(w.welcome()))
	if err != nil || len(v.Problems) != 1 || v.Problems[0].Path != "/definition/steps/1/kind" ||
		!strings.Contains(v.Problems[0].Message, "policy") {
		t.Fatalf("problems %+v, %v; want the post step's kind", v.Problems, err)
	}
	if !slices.Equal(v.Allowed.StepKinds, []string{"assistant"}) || v.Allowed.Limits.WorkflowsPerChannel != 1 {
		t.Errorf("allowed %+v", v.Allowed)
	}
	w.setPolicy(t, func(p *workflows.Policy) { p.StepKinds = nil })
	_, err = w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	second := w.request(w.welcome())
	second.Name = "Second"
	_, err = w.s.Create(w.as(w.owner), second)
	if !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("past the channel's one workflow: %v", err)
	}
}

// of are the entries of action.
func (a *auditLog) of(action audit.Action) []audit.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []audit.Entry
	for _, e := range a.entries {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

// A writer learns from validateWorkflow whether only admins create, without
// reading the policy itself.
func TestAWriterLearnsWhoMayCreateFromValidate(t *testing.T) {
	w := newWorld(t)
	v, err := w.s.Validate(w.as(w.owner), w.request(w.welcome()))
	if err != nil || v.Allowed.Creators != workflows.CreatorsManagers {
		t.Fatalf("by default %q, %v; want managers", v.Allowed.Creators, err)
	}
	w.setPolicy(t, func(p *workflows.Policy) { p.Creators = workflows.CreatorsAdmins })
	v, err = w.s.Validate(w.as(w.owner), w.request(w.welcome()))
	if err != nil || v.Allowed.Creators != workflows.CreatorsAdmins {
		t.Errorf("after the admins narrowed it %q, %v; want admins", v.Allowed.Creators, err)
	}
}
