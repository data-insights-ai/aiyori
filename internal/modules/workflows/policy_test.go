// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// setPolicy stores p as the admin, from the version stored.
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

// Until an admin sets one, the policy is the default, which narrows
// nothing; everyone reads it, and admins alone change it, from the
// version they read.
func TestAdminsSetThePolicyFromTheVersionTheyRead(t *testing.T) {
	w := newWorld(t)
	read, err := w.s.Policy(w.as(w.member))
	if err != nil || read.Version != 0 || read.Creators != workflows.CreatorsManagers || read.StepKinds != nil ||
		read.Limits != workflows.DefaultLimits || read.RetentionDays != 0 {
		t.Fatalf("default %+v, %v", read, err)
	}
	read.RetentionDays = 30
	if _, err := w.s.SetPolicy(w.as(w.owner), read); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a channel's owner set it: %v", err)
	}
	set, err := w.s.SetPolicy(w.as(w.admin), read)
	if err != nil || set.Version != 1 || set.UpdatedBy != w.admin || set.RetentionDays != 30 {
		t.Fatalf("set %+v, %v", set, err)
	}
	if _, err := w.s.SetPolicy(w.as(w.admin), read); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("from a version no longer stored: %v", err)
	}
	if !slices.Contains(w.audit.actions(), audit.WorkflowPolicyUpdated) {
		t.Errorf("audited %v", w.audit.actions())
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
	if _, err := w.s.Create(w.as(w.owner), other); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a channel's owner created one: %v", err)
	}
	write := workflows.Change{Version: wf.Version, Definition: []byte(w.welcome())}
	if _, err := w.s.Update(w.as(w.owner), wf.ID, write); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a channel's owner wrote a version: %v", err)
	}
	off := false
	wf, err = w.s.Update(w.as(w.owner), wf.ID, workflows.Change{Version: wf.Version, Enabled: &off})
	if err != nil {
		t.Fatalf("a channel's owner disabled it: %v", err)
	}
	on := true
	if _, err := w.s.Update(w.as(w.owner), wf.ID, workflows.Change{Version: wf.Version, Enabled: &on}); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a channel's owner enabled it: %v", err)
	}
	if _, err := w.s.Create(w.as(w.admin), other); err != nil {
		t.Errorf("an admin created one: %v", err)
	}
}

// A step of a kind the policy does not allow is a problem of the
// definition; the channel holds the policy's workflows at most.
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
	w.setPolicy(t, func(p *workflows.Policy) { p.StepKinds = nil })
	if _, err := w.s.Create(w.as(w.owner), w.request(w.welcome())); err != nil {
		t.Fatal(err)
	}
	second := w.request(w.welcome())
	second.Name = "Second"
	if _, err := w.s.Create(w.as(w.owner), second); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("past the channel's one workflow: %v", err)
	}
}
