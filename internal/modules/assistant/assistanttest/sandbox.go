// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// Sandboxes is an in-memory assistant.SandboxRuns on the confirmations of
// a Hooks store: a run that ends decides its confirmation there, which
// records the answer's job to resume (Hooks.Resumed). Started lists the
// runs admission started, as the queue would enqueue their jobs.
type Sandboxes struct {
	mu      sync.Mutex
	hooks   *Hooks
	runs    []sandbox.SandboxRun
	places  map[uuid.UUID]int
	started []uuid.UUID
	// attached counts the files each run gave (ClaimOutput).
	attached map[uuid.UUID]int
}

// NewSandboxes returns an empty store on hooks.
func NewSandboxes(hooks *Hooks) *Sandboxes {
	return &Sandboxes{hooks: hooks, places: map[uuid.UUID]int{}}
}

// Queue implements assistant.SandboxRuns.
func (s *Sandboxes) Queue(
	ctx context.Context, c runs.Confirmation, run sandbox.SandboxRun, l sandbox.SandboxLimits, at time.Time,
) ([]sandbox.Placing, error) {
	if err := s.hooks.Ask(ctx, c); err != nil {
		return nil, err
	}
	defer s.lock()()
	run.Job = c.Job
	run.State = sandbox.SandboxQueued
	s.runs = append(s.runs, run)
	return s.admit(l, at), nil
}

// Run implements assistant.SandboxRuns.
func (s *Sandboxes) Run(_ context.Context, id uuid.UUID) (sandbox.SandboxRun, error) {
	defer s.lock()()
	if i := slices.IndexFunc(s.runs, func(r sandbox.SandboxRun) bool { return r.ID == id }); i >= 0 {
		return s.runs[i], nil
	}
	return sandbox.SandboxRun{}, assistant.ErrNotFound
}

// Result implements assistant.SandboxRuns.
func (s *Sandboxes) Result(_ context.Context, replyID uuid.UUID, callID string) (sandbox.SandboxRun, error) {
	defer s.lock()()
	for _, r := range s.runs {
		ended := r.State == sandbox.SandboxDone || r.State == sandbox.SandboxTimedOut || r.State == sandbox.SandboxFailed
		if ended && r.Job.ReplyID == replyID && r.CallID == callID {
			return r, nil
		}
	}
	return sandbox.SandboxRun{}, assistant.ErrNotFound
}

// Finish implements assistant.SandboxRuns.
func (s *Sandboxes) Finish(_ context.Context, run sandbox.SandboxRun, l sandbox.SandboxLimits, at time.Time) ([]sandbox.Placing, error) {
	if strings.Contains(run.Output, "\x00") {
		return nil, errNUL
	}
	defer s.lock()()
	i := slices.IndexFunc(s.runs, func(r sandbox.SandboxRun) bool { return r.ID == run.ID })
	if i < 0 || s.runs[i].State != sandbox.SandboxRunning {
		return nil, nil
	}
	run.FinishedAt = &at
	s.runs[i] = run
	s.hooks.mu.Lock()
	if s.hooks.settle(run.ConfirmationID, runs.ConfirmationConfirmed, at) {
		j := run.Job
		j.Confirmation = run.ConfirmationID
		s.hooks.resumed = append(s.hooks.resumed, j)
	}
	s.hooks.mu.Unlock()
	return s.admit(l, at), nil
}

// Cancel implements assistant.SandboxRuns.
func (s *Sandboxes) Cancel(_ context.Context, replyID uuid.UUID, l sandbox.SandboxLimits, at time.Time) ([]sandbox.Placing, error) {
	defer s.lock()()
	for i, r := range s.runs {
		if r.Job.ReplyID == replyID && (r.State == sandbox.SandboxQueued || r.State == sandbox.SandboxRunning) {
			s.runs[i].State, s.runs[i].FinishedAt = sandbox.SandboxCanceled, &at
			delete(s.places, r.ID)
		}
	}
	return s.admit(l, at), nil
}

// Admit implements assistant.SandboxRuns.
func (s *Sandboxes) Admit(_ context.Context, l sandbox.SandboxLimits, at time.Time) ([]sandbox.Placing, error) {
	defer s.lock()()
	return s.admit(l, at), nil
}

// Started returns the runs admission started so far, in order, and
// forgets them.
func (s *Sandboxes) Started() []uuid.UUID {
	defer s.lock()()
	out := s.started
	s.started = nil
	return out
}

func (s *Sandboxes) admit(l sandbox.SandboxLimits, at time.Time) []sandbox.Placing {
	var open []sandbox.SandboxLoad
	for _, r := range s.runs {
		if r.State == sandbox.SandboxQueued || r.State == sandbox.SandboxRunning {
			open = append(open, sandbox.SandboxLoad{
				ID: r.ID, Running: r.State == sandbox.SandboxRunning, Network: r.Network, Slot: r.Slot, Person: r.Job.RequestedBy,
				Channel: r.Job.ChannelID, Template: r.SkillID, Resources: r.Resources,
			})
		}
	}
	admission := sandbox.Admit(open, l)
	var out []sandbox.Placing
	for i, r := range s.runs {
		placing := sandbox.Placing{RunID: r.ID, ReplyID: r.Job.ReplyID, AssistantID: r.Job.AssistantID}
		place, queued := admission.Places[r.ID]
		slot, starts := admission.Start[r.ID]
		switch {
		case queued && s.places[r.ID] != place:
			s.places[r.ID], placing.Place = place, place
		case starts:
			s.runs[i].State, s.runs[i].StartedAt, s.runs[i].Slot = sandbox.SandboxRunning, &at, slot
			delete(s.places, r.ID)
			s.started = append(s.started, r.ID)
		default:
			continue
		}
		out = append(out, placing)
	}
	return out
}

func (s *Sandboxes) lock() func() {
	s.mu.Lock()
	return s.mu.Unlock
}

// Sandbox is an assistant.Sandbox that runs nothing: it records each
// spec and answers Result, or Err; Echo names a value of the command's
// environment it writes after Result's output, as a script that prints it,
// and EchoProxy the proxy credential of its command, as given and as the
// Proxy-Authorization header its client sends.
type Sandbox struct {
	mu        sync.Mutex
	Result    sandbox.SandboxResult
	Err       error
	Echo      string
	EchoProxy bool
	// OnRun, when set, runs inside each run with its context; an error it
	// returns fails the run, as a sandbox stopped midway does.
	OnRun func(ctx context.Context) error
	specs []sandbox.SandboxSpec
}

// Run implements assistant.Sandbox.
func (s *Sandbox) Run(ctx context.Context, spec sandbox.SandboxSpec) (sandbox.SandboxResult, error) {
	if s.OnRun != nil {
		if err := s.OnRun(ctx); err != nil {
			return sandbox.SandboxResult{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.specs = append(s.specs, spec)
	res := s.Result
	if s.Echo != "" {
		res.Output += spec.Env[s.Echo]
	}
	if s.EchoProxy {
		res.Output += " " + spec.ProxyAuth + "\nProxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(spec.ProxyAuth))
	}
	return res, s.Err
}

// Specs are the runs asked for so far.
func (s *Sandbox) Specs() []sandbox.SandboxSpec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.specs)
}
