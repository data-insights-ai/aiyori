// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// waits is a definition of n wait steps under trigger.
func waits(trigger string, n int) string {
	steps := make([]string, n)
	for i := range steps {
		steps[i] = `{"id":"s` + strconv.Itoa(i) + `","kind":"wait","minutes":1}`
	}
	return `{"trigger":` + trigger + `,"steps":[` + strings.Join(steps, ",") + `]}`
}

// pathsOf are the paths of the problems the policy names.
func pathsOf(problems []workflows.Problem) []string {
	var out []string
	for _, p := range problems {
		if strings.Contains(p.Message, "policy") {
			out = append(out, p.Path)
		}
	}
	return out
}

// The policy's steps per definition and shortest schedule interval hold
// at their value and refuse one past it, as a problem on the field that
// validateWorkflow reports and createWorkflow and updateWorkflow refuse;
// allowed names every limit.
func TestThePolicyBoundsStepsAndScheduleIntervals(t *testing.T) {
	w := newWorld(t)
	w.setPolicy(t, func(p *workflows.Policy) {
		p.Limits.StepsPerDefinition, p.Limits.BranchesPerParallel = 3, 4
		p.Limits.MinIntervalMinutes, p.Limits.DataPerRun = 10, 4096
	})
	member := `{"kind":"member"}`
	for _, c := range []struct {
		name string
		def  string
		want []string
	}{
		{"three steps", waits(member, 3), nil},
		{"four steps", waits(member, 4), []string{"/definition/steps"}},
		{"every 10 minutes", waits(`{"kind":"schedule","everyMinutes":10}`, 1), nil},
		{"every 9 minutes", waits(`{"kind":"schedule","everyMinutes":9}`, 1), []string{"/definition/trigger/everyMinutes"}},
		{"times 10 minutes apart", waits(`{"kind":"schedule","times":["09:10","09:00"],"timeZone":"Europe/Vienna"}`, 1), nil},
		{"times 9 minutes apart", waits(`{"kind":"schedule","times":["09:00","09:09"],"timeZone":"Europe/Vienna"}`, 1),
			[]string{"/definition/trigger/times"}},
		{"times 9 minutes apart over midnight", waits(`{"kind":"schedule","times":["00:04","23:55"],"timeZone":"Europe/Vienna"}`, 1),
			[]string{"/definition/trigger/times"}},
		{"over midnight on days apart", waits(`{"kind":"schedule","times":["00:04","23:55"],"weekdays":["mon","wed"],"timeZone":"Europe/Vienna"}`, 1), nil},
		{"over midnight on sunday and monday", waits(`{"kind":"schedule","times":["00:04","23:55"],"weekdays":["sun","mon"],"timeZone":"Europe/Vienna"}`, 1),
			[]string{"/definition/trigger/times"}},
		{"over midnight on a day of the month", waits(`{"kind":"schedule","times":["00:04","23:55"],"dayOfMonth":1,"timeZone":"Europe/Vienna"}`, 1), nil},
	} {
		v, err := w.s.Validate(w.as(w.owner), w.request(c.def))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := pathsOf(v.Problems); !slices.Equal(got, c.want) {
			t.Errorf("%s: problems %+v; want the policy's at %v", c.name, v.Problems, c.want)
		}
		if v.Allowed.Limits.StepsPerDefinition != 3 || v.Allowed.Limits.BranchesPerParallel != 4 ||
			v.Allowed.Limits.MinIntervalMinutes != 10 || v.Allowed.Limits.DataPerRun != 4096 {
			t.Errorf("%s: allowed %+v", c.name, v.Allowed.Limits)
		}
	}
	_, err := w.s.Create(w.as(w.owner), w.request(waits(member, 4)))
	var invalid *workflows.Invalid
	if !errors.As(err, &invalid) {
		t.Errorf("created past the steps: %v", err)
	}
	wf, err := w.s.Create(w.as(w.owner), w.request(waits(member, 3)))
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.s.Update(w.as(w.owner), wf.ID, workflows.Change{Version: wf.Version,
		Definition: []byte(waits(`{"kind":"schedule","everyMinutes":9}`, 1))})
	if !errors.As(err, &invalid) {
		t.Errorf("updated to a shorter interval: %v", err)
	}
}

// Every limit counts as at most its ceiling, also one set before the
// operator lowered it: the shortest interval as at least its floor.
func TestTheDefinitionLimitsCountAsAtMostTheirCeilings(t *testing.T) {
	w := newWorld(t)
	w.setPolicy(t, func(p *workflows.Policy) {
		p.Limits.StepsPerDefinition, p.Limits.BranchesPerParallel = 400, 15
		p.Limits.MinIntervalMinutes, p.Limits.DataPerRun = 2, 4<<20
	})
	low := workflows.DefaultCeilings
	low.StepsPerDefinition, low.BranchesPerParallel, low.MinIntervalMinutes, low.DataPerRun = 200, 10, 3, 2<<20
	s := workflows.NewService(workflows.Ports{Store: w.store, Audit: w.audit, Ceilings: low})
	got, err := s.Effective(w.as(w.member))
	want := workflows.DefaultLimits
	want.StepsPerDefinition, want.BranchesPerParallel, want.MinIntervalMinutes, want.DataPerRun = 200, 10, 3, 2<<20
	if err != nil || got.Limits != want {
		t.Errorf("effective %+v, %v; want %+v", got.Limits, err, want)
	}
}

// A policy past a ceiling, or below its floor, is refused at the limit.
func TestTheDefinitionLimitsStayWithinTheCeilings(t *testing.T) {
	w := newWorld(t)
	p := workflows.DefaultPolicy()
	c := workflows.DefaultCeilings
	c.MinIntervalMinutes = 3
	s := workflows.NewService(workflows.Ports{Store: w.store, Audit: w.audit, Ceilings: c})
	p.Limits.StepsPerDefinition, p.Limits.BranchesPerParallel = c.StepsPerDefinition+1, c.BranchesPerParallel+1
	p.Limits.MinIntervalMinutes, p.Limits.DataPerRun = c.MinIntervalMinutes-1, c.DataPerRun+1
	_, err := s.SetPolicy(w.as(w.admin), p)
	var invalid *workflows.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("set: %v", err)
	}
	var paths []string
	for _, pr := range invalid.Problems {
		paths = append(paths, pr.Path)
	}
	want := []string{"/limits/stepsPerDefinition", "/limits/branchesPerParallel", "/limits/minIntervalMinutes", "/limits/dataPerRun"}
	if !slices.Equal(paths, want) {
		t.Errorf("problems at %v; want %v", paths, want)
	}
}

// Every limit is part of a change: one left at 0 is refused like any
// value below its bound, never filled in from the stored policy.
func TestAPolicyChangeNamesEveryDefinitionLimit(t *testing.T) {
	w := newWorld(t)
	c := workflows.DefaultCeilings
	c.MinIntervalMinutes = 3
	s := workflows.NewService(workflows.Ports{Store: w.store, Audit: w.audit, Ceilings: c})
	p := workflows.DefaultPolicy()
	p.Limits.StepsPerDefinition, p.Limits.BranchesPerParallel, p.Limits.MinIntervalMinutes, p.Limits.DataPerRun = 0, 0, 0, 0
	_, err := s.SetPolicy(w.as(w.admin), p)
	var invalid *workflows.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("set: %v", err)
	}
	var paths []string
	for _, pr := range invalid.Problems {
		paths = append(paths, pr.Path)
	}
	want := []string{"/limits/stepsPerDefinition", "/limits/branchesPerParallel", "/limits/minIntervalMinutes", "/limits/dataPerRun"}
	if !slices.Equal(paths, want) {
		t.Errorf("problems at %v; want %v", paths, want)
	}
}

// The operator's ceilings stay within what the release protects: at most
// definition.MaxSteps steps, a floor of at most a day, two branches at
// least and at most a GiB of data per run.
func TestTheCeilingsStayWithinTheRelease(t *testing.T) {
	err := workflows.DefaultCeilings.CheckCeilings()
	if err != nil {
		t.Errorf("the defaults: %v", err)
	}
	for name, change := range map[string]func(*workflows.Limits){
		"steps":                     func(c *workflows.Limits) { c.StepsPerDefinition = 1001 },
		"branches":                  func(c *workflows.Limits) { c.BranchesPerParallel = 1 },
		"branches past the release": func(c *workflows.Limits) { c.BranchesPerParallel = 21 },
		"interval":                  func(c *workflows.Limits) { c.MinIntervalMinutes = 1441 },
		"data":                      func(c *workflows.Limits) { c.DataPerRun = 1<<30 + 1 },
	} {
		c := workflows.DefaultCeilings
		change(&c)
		err := c.CheckCeilings()
		if err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// The same time twice is a problem of its own, not an interval too short.
func TestAScheduleNamesEachTimeOnce(t *testing.T) {
	w := newWorld(t)
	v, err := w.s.Validate(w.as(w.owner), w.request(waits(`{"kind":"schedule","times":["09:00","09:00"],"timeZone":"Europe/Vienna"}`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Problems) != 1 || v.Problems[0].Path != "/definition/trigger/times/1" || v.Problems[0].Code != "sameTime" {
		t.Errorf("problems %+v; want the same time twice at the second", v.Problems)
	}
}

// Times that are no text are problems of their fields; they are neither
// compared nor counted as an interval, so no value makes the check fail.
func TestScheduleTimesThatAreNoTextAreProblems(t *testing.T) {
	w := newWorld(t)
	for _, times := range []string{`[{},{}]`, `[[1],[1]]`, `[{},"09:00",{}]`} {
		v, err := w.s.Validate(w.as(w.owner), w.request(waits(`{"kind":"schedule","times":`+times+`,"timeZone":"Europe/Vienna"}`, 1)))
		if err != nil {
			t.Fatalf("%s: %v", times, err)
		}
		if len(v.Problems) == 0 || !strings.HasPrefix(v.Problems[0].Path, "/definition/trigger/times/") {
			t.Errorf("%s: problems %+v; want the times' fields", times, v.Problems)
		}
	}
}

// A parallel step holds at most the policy's branches.
func TestThePolicyBoundsTheBranchesOfAParallelStep(t *testing.T) {
	w := newWorld(t)
	w.setPolicy(t, func(p *workflows.Policy) { p.Limits.BranchesPerParallel = 2 })
	fork := func(n int) string {
		branches := make([]string, n)
		for i := range branches {
			branches[i] = `{"steps":[{"id":"b` + strconv.Itoa(i) + `","kind":"wait","minutes":1}]}`
		}
		return `{"trigger":{"kind":"member"},"steps":[{"id":"fork","kind":"parallel","branches":[` + strings.Join(branches, ",") + `]}]}`
	}
	for n, want := range map[int][]string{2: nil, 3: {"/definition/steps/0/branches"}} {
		v, err := w.s.Validate(w.as(w.owner), w.request(fork(n)))
		if err != nil {
			t.Fatal(err)
		}
		if got := pathsOf(v.Problems); !slices.Equal(got, want) {
			t.Errorf("%d branches: problems %+v; want the policy's at %v", n, v.Problems, want)
		}
	}
}
