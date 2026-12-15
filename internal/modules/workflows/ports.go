// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store keeps the workflows and their versions; internal/postgres
// implements it. A lookup that finds nothing returns ErrNotFound. Each
// change writes ev in its transaction.
type Store interface {
	// Workflows returns a channel's workflows, oldest first.
	Workflows(ctx context.Context, channelID uuid.UUID) ([]Workflow, error)
	Workflow(ctx context.Context, id uuid.UUID) (Workflow, error)
	// Insert stores w at version 1, written by w.OwnerID; ErrConflict when
	// its channel has a workflow of that name or limit workflows already,
	// counted with the insert.
	Insert(ctx context.Context, w Workflow, limit int, ev Event) error
	// Update stores w's name, state, owner and version and, when newVersion,
	// its definition as version w.Version written by by, if the workflow's
	// version, state, owner and name are still those of read, checked under
	// the row's lock; ErrConflict otherwise, or for a taken name. So a
	// change computed from a row another change replaced meanwhile (a
	// disable, an erased owner) is refused, not written over it.
	Update(ctx context.Context, w, read Workflow, newVersion bool, by uuid.UUID, ev Event) error
	// Delete removes a workflow with its versions and runs, and returns the
	// service account it had, zero for none.
	Delete(ctx context.Context, id uuid.UUID, ev Event) (uuid.UUID, error)
	// Versions returns up to limit versions below before, the newest first.
	Versions(ctx context.Context, id uuid.UUID, before, limit int) ([]Version, error)
	// OwnedBy returns the workflows a person owns, oldest first.
	OwnedBy(ctx context.Context, userID uuid.UUID) ([]Workflow, error)
	// VersionsBy returns the versions a person wrote, oldest first.
	VersionsBy(ctx context.Context, userID uuid.UUID) ([]WrittenVersion, error)
	// ErasePerson pauses the workflows the person owns and makes them and
	// the versions and the runs they started name them no more, as changed
	// at at. Every workflow that
	// lost its owner gets its event, and it returns the ones it paused,
	// those that were enabled.
	ErasePerson(ctx context.Context, userID uuid.UUID, at time.Time) ([]Workflow, error)
	RunStore
}

// RunStore keeps the workflow runs, their steps and the schedules' next
// times. A run left running has its job (workflows.advance) enqueued in
// the transaction that left it so; a run that ends starts the oldest one
// of its workflow that queued.
type RunStore interface {
	// VersionOf returns the definition of one version of a workflow.
	VersionOf(ctx context.Context, workflowID uuid.UUID, version int) ([]byte, error)
	// Triggered returns the enabled workflows with an owner whose current
	// version's trigger is of kind and listens in channelID: the place
	// it names, or the workflow's own channel when it names none.
	Triggered(ctx context.Context, kind string, channelID uuid.UUID) ([]Workflow, error)
	// InsertRun stores r under the workflow's lock: skipped when the
	// workflow started l.PerHour runs in the hour before r.CreatedAt,
	// queued when l.AtOnce of its runs are open, running otherwise. A run
	// of the workflow with r.TriggerKey is returned instead, with false.
	InsertRun(ctx context.Context, r Run, l RunLimits) (Run, bool, error)
	Run(ctx context.Context, id uuid.UUID) (Run, error)
	// Runs returns up to limit runs of a workflow below before (zero: from
	// the newest), the newest first.
	Runs(ctx context.Context, workflowID, before uuid.UUID, limit int) ([]Run, error)
	// RunSteps returns the steps a run reached, in the order they started.
	RunSteps(ctx context.Context, runID uuid.UUID) ([]StepRun, error)
	// ClaimStep records step at the run's position as started, unless it
	// has a record there, which it returns with its effect id; under the
	// run's lock and only while the run is running at step.Path
	// (ErrConflict otherwise).
	ClaimStep(ctx context.Context, runID uuid.UUID, step StepRun) (StepRun, error)
	// MoveRun writes next over the run, with steps' records, if the run is
	// still in from's state at from's position (ErrConflict otherwise),
	// and writes ev.
	MoveRun(ctx context.Context, next, from Run, steps []StepRun, ev RunEvent) error
	// WakeRuns makes up to limit waiting runs whose wait or deadline
	// passed at now running again, and returns how many.
	WakeRuns(ctx context.Context, now time.Time, limit int) (int, error)
	// FailedInARow counts how many of the workflow's last ended runs, up to
	// n, failed.
	FailedInARow(ctx context.Context, workflowID uuid.UUID, n int) (int, error)
	// DueSchedule claims one enabled workflow with a schedule trigger whose
	// next time is unknown, of an older version or due at now, skipping
	// those another transaction holds, and calls fire with it, the due
	// time and whether that time is the current version's and passed while
	// the workflow was enabled. It stores the next time fire returns and
	// inserts the run it returns, as InsertRun does, returning it when it
	// was added. False when none was due.
	DueSchedule(ctx context.Context, now time.Time, l RunLimits, fire Fire) (bool, Run, error)
	// SetAccount gives the workflow its service account unless it has one,
	// and returns the one it has.
	SetAccount(ctx context.Context, workflowID, accountID uuid.UUID) (uuid.UUID, error)
	// RunsStartedBy returns the runs a person started, oldest first.
	RunsStartedBy(ctx context.Context, userID uuid.UUID) ([]Run, error)
}

// Chat is what the module needs of conversations; *chat.Service is one.
// It acts for the caller in the context.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
}

// Accounts tells what accounts are and which are enabled, and disables a
// deleted workflow's service account; identity and its service accounts
// answer it.
type Accounts interface {
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	DisableIntegrationAccount(ctx context.Context, accountID uuid.UUID) error
}

// Audit records what people did; the audit service is one.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service is built on.
type Ports struct {
	Store    Store
	Chat     Chat
	Accounts Accounts
	Audit    Audit
	Now      func() time.Time
}

// Fire is what a due schedule does: given the workflow, the time due and
// whether it is the current version's and passed while the workflow was
// enabled, the schedule's next time and the run to start, if any.
type Fire func(w Workflow, due time.Time, current bool) (next time.Time, start *Run, err error)
