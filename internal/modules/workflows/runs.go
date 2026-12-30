// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"uuid"
)

// RunState is where a workflow run is.
type RunState string

// The states of a run (docs/explanation/workflows.md, "Durable state"). Queued waits for a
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
// steps.ask.message): ids, short values and a command's text, never a
// message's, which is read when a step uses it.
type Run struct {
	ID         uuid.UUID
	WorkflowID uuid.UUID
	Version    int
	// ChannelID is the run's channel: the workflow's, whose side pays; zero
	// for a person's workflow's run.
	ChannelID uuid.UUID
	// PersonID is a person's workflow's run's person, whom it belongs to:
	// their topic hears of it and their personal side pays. Zero for others.
	PersonID uuid.UUID
	State    RunState
	Trigger  string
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
	// Held keeps a new run's job from being queued: the request that
	// starts it moves its first steps itself (PostCopied), and its last
	// move queues the job. Never stored.
	Held bool
}

// Acted reports whether st failed after its step acted: its results
// would have passed the data per run. A retry claims such a step again
// with st's effect id, so what it did (a post, an answer) is not done
// twice; any other failed step gets a new attempt with a new id.
func (st StepRun) Acted() bool { return st.State == StepFailed && st.Error == ErrorDataLimit }

// postingKinds are the step kinds that post a message under their effect
// id: the post, the ask with its buttons, the poll, the entry's message
// and the assistant's answer.
var postingKinds = map[string]bool{"post": true, "ask": true, "poll": true, "record": true, "agent": true}

// MessageID is the message st posted, which the run's history links to:
// its effect id, or its question to an agent that runs outside, once it
// acted (succeeded, or Acted); zero for a step that
// posts nothing or has not posted yet.
func (st StepRun) MessageID() uuid.UUID {
	if !postingKinds[st.Kind] || (st.State != StepSucceeded && !st.Acted()) {
		return uuid.UUID{}
	}
	if st.Question != (uuid.UUID{}) {
		return st.Question
	}
	return st.EffectID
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
	// Question is the message that asked an agent that runs outside; read
	// for a run's history only.
	Question uuid.UUID
}

// RunLimits bound the runs of one workflow (docs/explanation/workflows.md, "Limits").
type RunLimits struct {
	PerHour int
	AtOnce  int
}

// RunTimeout ends a run that is still open after it.
const RunTimeout = 30 * 24 * time.Hour

// Started is what a trigger hands a new run.
type Started struct {
	Trigger    string
	TriggerKey string
	StartedBy  uuid.UUID
	Depth      int
	Data       map[string]string
}

// StartedPrefix starts the trigger key of a run another workflow's start
// step started, before the step's effect id.
const StartedPrefix = "start:"

// Lead keeps in the data of a run that r starts which of the runs that led
// to it fill a data set, r itself when it fills one: its text may hold what
// any of them read, so who may not read that there does not read it here
// (docs/explanation/data-sets.md, "Who writes").
func (r Run) Lead(data map[string]string, fills bool) {
	starters := r.Data[startersKey]
	if fills {
		starters = strings.TrimSpace(r.ID.String() + " " + starters)
	}
	if starters != "" {
		data[startersKey] = starters
	}
}

// Starters are the runs filling a data set that led to r, the last first; the policy's run
// depth bounds them. One that cannot be read is the zero id, which no run
// has.
func (r Run) Starters() []uuid.UUID {
	names := strings.Fields(r.Data[startersKey])
	out := make([]uuid.UUID, len(names))
	for i, name := range names {
		if id, err := uuid.Parse(name); err == nil {
			out[i] = id
		}
	}
	return out
}

// StartedByRun reports whether another run started r.
func (r Run) StartedByRun() bool { return strings.HasPrefix(r.TriggerKey, StartedPrefix) }

// startersKey names the runs filling a data set that led to a run.
const startersKey = "run.starters"

// Limited is a new run r as the workflow's limits leave it, with lastHour
// runs started in the hour before it and open ones running or waiting:
// skipped past the runs per hour (shown, never started), queued past the
// runs at once (started when one ends), running otherwise.
func Limited(r Run, lastHour, open int, l RunLimits) Run {
	switch {
	case lastHour >= l.PerHour:
		r.State, r.Error, r.EndedAt = RunSkipped, ErrorPerHour, r.CreatedAt
		if r.Held {
			// Its request is refused and may come again with its key.
			r.TriggerKey = "skipped:" + r.ID.String()
		}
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
	ErrorPerHour    = "perHour"
	ErrorStepFailed = "stepFailed"
	ErrorOwnerLost  = "ownerLost"
	// ErrorSourcePaused holds a copy of an event rule that was paused
	// when the upgrade copied it (copies).
	ErrorSourcePaused = "sourcePaused"
	// ErrorReview pauses a copy of a recurring task an agent set without
	// the person's yes, or with a key or in a channel that bounded it: as
	// a workflow it would act on their full access, so they enable it.
	ErrorReview    = "review"
	ErrorPlaceLost = "placeLost"
	// ErrorFormDeleted pauses a workflow whose standing form a person
	// deleted: posting it again would undo that behind their back.
	ErrorFormDeleted = "formDeleted"
	ErrorTimedOut    = "timedOut"
	ErrorUnavailable = "stepUnavailable"
	ErrorVersionGone = "versionGone"
	// ErrorOwnerChanged ends a run of an older version once another
	// person took the workflow over.
	ErrorOwnerChanged = "ownerChanged"
	// ErrorAccountLost is a post the workflow's own account may no longer
	// make: it was disabled.
	ErrorAccountLost = "accountLost"
	// ErrorAgentLost is an agent step whose agent is disabled or deleted, or
	// may no longer answer for another reason than the two below.
	ErrorAgentLost = "agentLost"
	// ErrorAgentNotMember is an agent step whose agent is no member of its
	// place, and may not be asked there without being one.
	ErrorAgentNotMember = "agentNotMember"
	// ErrorAssistantsOff is an agent step whose place has assistants off.
	ErrorAssistantsOff = "assistantsOff"
	// ErrorAgentLimit is an agent step that a cap, the hour's runs
	// or billing refused: a spending limit, no key that pays, or too many
	// runs of the hour.
	ErrorAgentLimit = "agentLimit"
	// ErrorAgentUnreachable is an agent step whose agent could not be
	// reached: its webhook never took the question, integrations is off, or
	// the chain of agents is too long.
	ErrorAgentUnreachable = "agentUnreachable"
	// ErrorAgentTimedOut is an agent step whose agent, one that runs
	// outside, did not answer before the step's deadline.
	ErrorAgentTimedOut = "agentTimedOut"
	// ErrorNotAllowed: a step of a kind the workspace's policy no longer
	// allows; the workflow pauses.
	ErrorNotAllowed = "stepNotAllowed"
	// ErrorDataLimit: the run's data would pass the policy's data per run;
	// the step whose results would pass it fails with it, or none when
	// the trigger's values already do.
	ErrorDataLimit = "dataLimit"
	// ErrorRunDepth: a start step past the policy's depth of what runs
	// cause, as a loop between workflows meets.
	ErrorRunDepth = "runDepth"
	// ErrorInputTooLong: the message that asks for a connector step's call,
	// so nobody could see what they say yes to, or that asks an agent that
	// runs outside would be longer than a message may be.
	ErrorInputTooLong = "inputTooLong"
	// ErrorInputRestricted: whoever would allow a connector step's call may
	// not read what it sends, which holds restricted data.
	ErrorInputRestricted = "inputRestricted"
)

// Abandoned is a step still running in a run that ended.
type Abandoned struct {
	RunID, WorkflowID uuid.UUID
	// Workflow is the run's workflow as far as closing needs it (its
	// scope, owner and account), also when it was deleted while a hold
	// keeps the run.
	Workflow Workflow
	RunState RunState
	RunError string
	Step     StepRun
}

// PostedStep is a step of a run, found by the message it posted.
type PostedStep struct {
	RunID      uuid.UUID
	WorkflowID uuid.UUID
	Version    int
	ChannelID  uuid.UUID
	// Depth is the run's.
	Depth int
	Path  string
	Kind  string
}

// Armed is an enabled workflow and since when it is: last enabled, else
// created. What happened before (an entry overdue while it was off)
// fires nothing.
type Armed struct {
	Workflow
	Since time.Time
}

// Fire is what a due schedule does: given the workflow, the time due and
// whether it is the current version's and passed while the workflow was
// enabled, the schedule's next time and the runs to start, each with the
// limits of its channel's runs.
type Fire func(w Workflow, due time.Time, current bool) (next time.Time, starts []Start, err error)

// Start is a run to insert within the limits of its channel's runs.
type Start struct {
	Run    Run
	Limits RunLimits
}

// A run has one position per open branch (docs/explanation/workflows.md, "Durable state"):
// Position is the run's own, and each branch of a parallel step the run
// started keeps where it is in the run's data, under BranchKey, as the
// run keeps its thread and its reminders there. The value is the path of
// the branch's step, or BranchEnded once it ended. The join drops a
// parallel step's branches.

// BranchEnded is a branch that ended with its last step.
const BranchEnded = "ended"

// branchPrefix starts the names under which a run keeps its branches.
const branchPrefix = "run.branch."

// BranchKey is the name in a run's data of the branch at path
// (/steps/2/branches/1).
func BranchKey(branch string) string { return branchPrefix + branch }

// BranchOfKey is the branch a name of the run's data keeps, if it keeps
// one.
func BranchOfKey(key string) (string, bool) { return strings.CutPrefix(key, branchPrefix) }

// Positions are the paths of the steps a run does next: its open
// branches', the innermost first, so a branch that ends lets its
// parallel step join in the same move, and the run's own last.
func (r Run) Positions() []string {
	var out []string
	for key, at := range r.Data {
		if _, ok := BranchOfKey(key); ok && strings.HasPrefix(at, "/") {
			out = append(out, at)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(strings.Count(b, "/branches/")-strings.Count(a, "/branches/"), strings.Compare(a, b))
	})
	if r.Position != "" {
		out = append(out, r.Position)
	}
	return out
}

// At reports whether the run does the step at path next: it is the run's
// position or an open branch's.
func (r Run) At(path string) bool {
	return path != "" && slices.Contains(r.Positions(), path)
}
