// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"time"
	"uuid"
)

// RunState is where a workflow run is.
type RunState string

// The states of a run (ADR 0037, "Durable state"). Queued waits for a
// place among the runs at once, skipped was past the runs per hour and
// never started; the last four end a run.
const (
	RunQueued    RunState = "queued"
	RunRunning   RunState = "running"
	RunWaiting   RunState = "waiting"
	RunSucceeded RunState = "succeeded"
	RunFailed    RunState = "failed"
	RunCanceled  RunState = "canceled"
	RunSkipped   RunState = "skipped"
)

// Ended reports whether a run in s does nothing more.
func (s RunState) Ended() bool {
	return s == RunSucceeded || s == RunFailed || s == RunCanceled || s == RunSkipped
}

// Run is one run of one version of a workflow. Data holds the trigger's
// values and the steps' results by reference name (trigger.author,
// steps.ask.message): ids and short values, never a message's text,
// which is read when a step uses it.
type Run struct {
	ID         uuid.UUID
	WorkflowID uuid.UUID
	Version    int
	// ChannelID is the run's channel: the workflow's, whose side pays.
	ChannelID uuid.UUID
	State     RunState
	Trigger   string
	// TriggerKey makes a trigger start one run per workflow and event:
	// the message, the member, the due time, the request.
	TriggerKey string
	// StartedBy is the person who started a command's run; zero otherwise
	// and once they were erased.
	StartedBy uuid.UUID
	Depth     int
	Data      map[string]string
	// Position is the path of the step the run does next (/steps/2), ""
	// once it ended.
	Position  string
	WaitUntil time.Time
	Deadline  time.Time
	// Error is a code of why the run failed (stepFailed, ownerLost).
	Error     string
	CreatedAt time.Time
	UpdatedAt time.Time
	EndedAt   time.Time
}

// StepState is how far a step of a run got.
type StepState string

// The states of a step.
const (
	StepRunning   StepState = "running"
	StepSucceeded StepState = "succeeded"
	StepFailed    StepState = "failed"
	StepSkipped   StepState = "skipped"
)

// StepRun is one step a run reached. EffectID is fixed before the step
// acts, so a job that runs twice acts once: chat posts a message once
// under it.
type StepRun struct {
	Path      string
	StepID    string
	Kind      string
	State     StepState
	EffectID  uuid.UUID
	Error     string
	StartedAt time.Time
	EndedAt   time.Time
}

// RunLimits bound the runs of one workflow (ADR 0037, "Limits").
type RunLimits struct {
	PerHour int
	AtOnce  int
}

// The limits of this release, until the policy makes them defaults
// admins change (ADR 0037, "Limits").
const (
	RunsPerHour = 120
	RunsAtOnce  = 10
	// MaxRunDepth is how deep what runs cause may go: a run a run caused
	// is one deeper, and past this nothing fires.
	MaxRunDepth = 3
	// FailuresBeforePause are the failed runs in a row that pause a
	// workflow.
	FailuresBeforePause = 5
	// RunTimeout ends a run that is still open after it.
	RunTimeout = 30 * 24 * time.Hour
)

// Started is what a trigger hands a new run.
type Started struct {
	Trigger    string
	TriggerKey string
	StartedBy  uuid.UUID
	Depth      int
	Data       map[string]string
}

// Limited is a new run r as the workflow's limits leave it, with lastHour
// runs started in the hour before it and open ones running or waiting:
// skipped past the runs per hour (shown, never started), queued past the
// runs at once (started when one ends), running otherwise.
func Limited(r Run, lastHour, open int, l RunLimits) Run {
	switch {
	case lastHour >= l.PerHour:
		r.State, r.Error, r.EndedAt = RunSkipped, ErrorPerHour, r.CreatedAt
	case open >= l.AtOnce:
		r.State = RunQueued
	default:
		r.State = RunRunning
	}
	return r
}

// The codes of why a run failed or was skipped, as getWorkflowRun gives
// them.
const (
	ErrorPerHour     = "perHour"
	ErrorStepFailed  = "stepFailed"
	ErrorOwnerLost   = "ownerLost"
	ErrorPlaceLost   = "placeLost"
	ErrorTimedOut    = "timedOut"
	ErrorUnavailable = "stepUnavailable"
	ErrorVersionGone = "versionGone"
)
