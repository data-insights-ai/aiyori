// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// Store keeps the workflows and their versions; internal/postgres
// implements it. A lookup that finds nothing returns ErrNotFound. Each
// change writes ev in its transaction.
type Store interface {
	// InTx runs fn so that what it changes through the store, and through
	// another module's, commits together or not at all. It takes chat's
	// holds shared first: a removal does so before it locks a workflow
	// (Delete), and the data sets a workflow fills do it after.
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// Workflows returns a channel's workflows, oldest first.
	Workflows(ctx context.Context, channelID uuid.UUID) ([]Workflow, error)
	Workflow(ctx context.Context, id uuid.UUID) (Workflow, error)
	// All returns up to limit of the workspace's workflows with an id
	// above after, by id.
	All(ctx context.Context, after uuid.UUID, limit int) ([]Workflow, error)
	// Insert stores w at version 1, written by w.WrittenBy (else
	// w.OwnerID), who enables it; ErrConflict when its channel has a
	// workflow of that name or limit workflows already, counted with the
	// insert. The workspace workflows, which have no channel, count
	// together.
	Insert(ctx context.Context, w Workflow, limit int, ev Event) error
	CopyStore
	// Labeled returns the workspace workflows of the labels, oldest
	// first, each as it stands in channelID: one paused there (PauseIn)
	// is disabled with the pause's reason.
	Labeled(ctx context.Context, labelIDs []uuid.UUID, channelID uuid.UUID) ([]Workflow, error)
	// PauseIn pauses a workspace workflow in one channel for reason, and
	// writes ev with it; false when it was paused there already.
	// at is when its cause happened (a failed run's end): a pause comes
	// too late, false, when the workflow was resumed there (ResumeIn) or
	// enabled (Resume) at or after it, checked under the workflow's lock
	// that those hold too.
	PauseIn(ctx context.Context, workflowID, channelID uuid.UUID, reason string, at time.Time, ev Event) (bool, error)
	// Resume ends a workspace workflow's pauses in its channels and counts
	// its failed runs in a row from at, writing ev with each channel it
	// resumed as ev's ChannelID: so a command's menu refetches once the
	// pause is gone.
	Resume(ctx context.Context, workflowID uuid.UUID, at time.Time, ev Event) error
	// ResumeIn ends a workspace workflow's pause in one channel, counts its
	// failed runs in a row there from at, and writes ev with it; false
	// when it was not paused there, and nothing is written.
	ResumeIn(ctx context.Context, workflowID, channelID uuid.UUID, at time.Time, ev Event) (bool, error)
	// PausedIn reports whether a workspace workflow is paused in a channel.
	PausedIn(ctx context.Context, workflowID, channelID uuid.UUID) (bool, error)
	// ResumedIn is when a workspace workflow was last resumed in a channel,
	// zero when never.
	ResumedIn(ctx context.Context, workflowID, channelID uuid.UUID) (time.Time, error)
	// Pauses are the pauses of each workspace workflow given, by channel,
	// the oldest first; one paused in none is left out.
	Pauses(ctx context.Context, workflowIDs []uuid.UUID) (map[uuid.UUID][]ChannelPause, error)
	// Commanded returns the enabled workflows whose current trigger is the
	// command, of every scope, oldest first.
	Commanded(ctx context.Context, command string) ([]Workflow, error)
	// WorkspaceCommandNames are the commands of the enabled workspace
	// workflows whose current trigger has one, each once.
	WorkspaceCommandNames(ctx context.Context) ([]string, error)
	// Everywhere are the enabled workspace workflows whose command works in
	// every channel.
	Everywhere(ctx context.Context) ([]Workflow, error)
	// LabelsChanged writes module.SlashCommandsChanged when a workspace
	// workflow's trigger is a command: a label on or off a channel brings
	// or takes its command there.
	LabelsChanged(ctx context.Context) error
	// Update stores w's name, state, owner and version and, when newVersion,
	// its definition as version w.Version written by by, if the workflow's
	// version, state, owner and name are still those of read, checked under
	// the row's lock; ErrConflict otherwise, or for a taken name. So a
	// change computed from a row another change replaced meanwhile (a
	// disable, an erased owner) is refused, not written over it. When the
	// owner changes, the open runs of every other version fail as
	// ErrorOwnerChanged in the same transaction, under the workflow's
	// lock: no run goes on for a new owner on a version they did not
	// approve.
	Update(ctx context.Context, w, read Workflow, newVersion bool, by uuid.UUID, ev Event) error
	// Delete removes a workflow with its versions and runs and, in the same
	// transaction, enqueues the job that retires its service account: it
	// leaves its places and is disabled. Under chat's holds lock, with the
	// holds held reads, the runs a legal hold keeps stay (docs/explanation/legal-holds.md), and
	// so does the workflow, deleted for every reader, until PurgeDeleted.
	Delete(ctx context.Context, id uuid.UUID, held Holds, ev Event) error
	// Versions returns up to limit versions below before, the newest first.
	Versions(ctx context.Context, id uuid.UUID, before, limit int) ([]Version, error)
	// PersonWorkflows returns a person's own workflows (scope person),
	// oldest first.
	PersonWorkflows(ctx context.Context, userID uuid.UUID) ([]Workflow, error)
	// OwnedBy returns the workflows a person owns, oldest first, their own
	// (scope person) among them.
	OwnedBy(ctx context.Context, userID uuid.UUID) ([]Workflow, error)
	// VersionsBy returns the versions a person wrote, oldest first.
	VersionsBy(ctx context.Context, userID uuid.UUID) ([]WrittenVersion, error)
	// ErasePerson deletes the person's own workflows (scope person), with
	// their runs, as Delete does under the holds held reads, and returns
	// them in deleted; it pauses the channels'
	// workflows the person owns and makes them, the
	// versions they wrote and every run that names them (RunsOf) name them
	// no more, as changed at at: a run loses who started it and each
	// trigger value that names or quotes them, and no ask waits for them.
	// Every workflow that lost
	// its owner gets its event, and it returns the ones it paused, those
	// that were enabled. A run a legal hold keeps keeps naming them.
	ErasePerson(ctx context.Context, userID uuid.UUID, at time.Time, held Holds) (paused, deleted []Workflow, err error)
	// Policy returns the workspace's policy; DefaultPolicy while none was set.
	Policy(ctx context.Context) (Policy, error)
	// SetPolicy stores p if the stored policy is still at version from,
	// checked under its row's lock; ErrConflict otherwise.
	SetPolicy(ctx context.Context, p Policy, from int) error
	// ChannelLimits returns a channel's own limits; at version 0, with
	// none set, while its owners set none.
	ChannelLimits(ctx context.Context, channelID uuid.UUID) (ChannelLimits, error)
	// SetChannelLimits stores l if the channel's are still at version
	// from, checked under their row's lock, and writes ev; ErrConflict
	// otherwise.
	SetChannelLimits(ctx context.Context, l ChannelLimits, from int, ev Event) error
	// ChannelRetentions returns the channels whose owners set their own
	// period for run data, with it in days.
	ChannelRetentions(ctx context.Context) (map[uuid.UUID]int, error)
	RunStore
	AskStore
}

// RunStore keeps the workflow runs, their steps and the schedules' next
// times. A run left running has its job (workflows.advance) enqueued in
// the transaction that left it so. Whatever changes how many of a
// workflow's runs are open (inserting, moving, ending, retrying a run,
// firing a schedule, changing the owner) holds the workflow's lock, so
// the runs at once stay within their limit; a running or waiting run
// that ends starts the oldest queued one.
type RunStore interface {
	// VersionOf returns the definition of one version of a workflow.
	VersionOf(ctx context.Context, workflowID uuid.UUID, version int) ([]byte, error)
	// Triggered returns the enabled workflows with an owner whose current
	// version's trigger is of kind and listens in channelID: the place
	// it names, or the workflow's own channel when it names none.
	Triggered(ctx context.Context, kind string, channelID uuid.UUID) ([]Workflow, error)
	// TriggeredEverywhere returns up to limit enabled workflows that act
	// (Workflow.Acts) whose current version's trigger is of kind, by id
	// after the cursor, in every channel and label, each with when it was
	// last enabled.
	TriggeredEverywhere(ctx context.Context, kind string, after uuid.UUID, limit int) ([]Armed, error)
	// InsertRun stores r under the workflow's lock: skipped when the
	// workflow started l.PerHour runs in r's channel in the hour before
	// r.CreatedAt, queued when l.AtOnce of its runs there are open,
	// running otherwise. A run of the workflow with r.TriggerKey is
	// returned instead, with false. Counted per channel, a workspace
	// workflow's runs in each labeled channel keep that channel's
	// limits; a channel's workflow runs only in its own.
	InsertRun(ctx context.Context, r Run, l RunLimits) (Run, bool, error)
	// RunByTrigger returns the run InsertRun would return for the key.
	RunByTrigger(ctx context.Context, workflowID uuid.UUID, triggerKey string) (Run, error)
	Run(ctx context.Context, id uuid.UUID) (Run, error)
	// Runs returns up to limit runs of a workflow in channelID (zero:
	// in every channel) below before (zero: from the newest), the newest
	// first.
	Runs(ctx context.Context, workflowID, channelID, before uuid.UUID, limit int) ([]Run, error)
	// RunSteps returns the steps a run reached, in the order they started.
	RunSteps(ctx context.Context, runID uuid.UUID) ([]StepRun, error)
	// ClaimStep records step at the run's position as started, unless it
	// has a record there, which it returns with its effect id; under the
	// run's lock and only while the run is running at step.Path
	// (ErrConflict otherwise).
	ClaimStep(ctx context.Context, runID uuid.UUID, step StepRun) (StepRun, error)
	// MoveRun writes next over the run, with steps' records, under the
	// workflow's lock, if the run is still as from left it: its state,
	// position and last change (ErrConflict otherwise), and writes ev. A
	// running or waiting run that ends starts the oldest queued one of
	// its channel.
	MoveRun(ctx context.Context, next, from Run, steps []StepRun, ev RunEvent) error
	// RetryRun lets the failed run from go on as next, under the
	// workflow's lock: running, or queued when l.AtOnce runs of its
	// channel are open. ErrConflict when the run moved meanwhile, or the
	// workflow no longer acts (Workflow.Acts) at the run's version.
	RetryRun(ctx context.Context, next, from Run, l RunLimits) (Run, error)
	// WakeRuns makes up to limit waiting runs whose wait ended at now, and
	// whose deadline did not pass, running again, and returns how many.
	WakeRuns(ctx context.Context, now time.Time, limit int) (int, error)
	// WakeStep wakes the open run whose current step has effectID (what
	// it posted, which someone answered), unless its deadline passed at
	// now: a waiting run becomes running, a running one gets a later last
	// change, and either gets a job. So a job at work on that step finds
	// its move refused, and the new job acts with what woke the run. False
	// when no open run's current step has that effect.
	WakeStep(ctx context.Context, effectID uuid.UUID, now time.Time) (bool, error)
	// Confirm stores that a person confirmed a version's calls in a
	// browser session, takes what this and earlier versions waited for, and
	// wakes the version's waiting runs, as WakeStep wakes one. It compares
	// the version under the workflow's lock, so none is written between:
	// ErrStale when another is current, and with Asked ErrUnseen unless the
	// person was asked about this version, or confirmed it already, and no
	// earlier version still waits for an answer.
	Confirm(ctx context.Context, c Confirmation) error
	// ConfirmedBy lists who confirmed a version, by id.
	ConfirmedBy(ctx context.Context, workflowID uuid.UUID, version int) ([]uuid.UUID, error)
	// EnablerOf is who last wrote or enabled a version (Insert, and Update
	// with Event.Enables), ErrNotFound when nobody did or they were erased.
	EnablerOf(ctx context.Context, workflowID uuid.UUID, version int) (uuid.UUID, error)
	// PostOf is the post step whose message is messageID, ErrNotFound for
	// any other message.
	PostOf(ctx context.Context, messageID uuid.UUID) (PostedStep, error)
	// RunAtStep returns the open run whose current step, still running,
	// has effectID; ErrNotFound when there is none.
	RunAtStep(ctx context.Context, effectID uuid.UUID) (Run, error)
	// AbandonedSteps returns up to limit steps of kind still running in runs
	// that ended, oldest first: a cancel, a timeout or a new owner ended
	// the run while the step waited. Of workflowID's runs, or of every
	// workflow's with the zero id.
	AbandonedSteps(ctx context.Context, kind string, workflowID uuid.UUID, limit int) ([]Abandoned, error)
	// SettleAbandoned ends such a step as end says, under the locks a
	// retry takes (the workflow's runs and the run's row), if the run is
	// still ended and the step still runs with the effect ab found, and
	// calls cancel in the same transaction: a failing cancel ends nothing.
	// False when the run or the step moved on meanwhile (a retry), which
	// leaves both, and the answer, as they are.
	SettleAbandoned(ctx context.Context, ab Abandoned, end StepRun, cancel func(ctx context.Context) error) (bool, error)
	// OverdueRuns returns up to limit runs not ended whose deadline passed
	// at now, in any state.
	OverdueRuns(ctx context.Context, now time.Time, limit int) ([]Run, error)
	// RequeueIdle enqueues the job of up to limit running runs that
	// nothing moved since before, and returns how many; a job still
	// waiting for its run makes the enqueue add nothing.
	RequeueIdle(ctx context.Context, before time.Time, limit int) (int, error)
	// ExpireRunData empties the data of up to limit runs that ended
	// before e.Before in e.Channel (every channel when zero), oldest first,
	// but those the holds held reads keep; it returns how many. The store
	// reads the holds under chat's holds lock, in its transaction.
	ExpireRunData(ctx context.Context, e records.Expiry, held Holds, limit int) (int, error)
	// PurgeDeleted reads up to limit workflows deleted while a legal hold
	// kept some of their runs, by id after the cursor, deletes the runs the
	// holds held reads no longer keep and each workflow left without runs;
	// it returns how many workflows went and the cursor of the next page,
	// zero after the last. A page of held workflows never stops the purge
	// of those behind it.
	PurgeDeleted(ctx context.Context, held Holds, after uuid.UUID, limit int) (purged int, next uuid.UUID, err error)
	// OpenRuns counts the runs not ended by state, and returns when the
	// oldest running one last moved; zero when none runs.
	OpenRuns(ctx context.Context) (map[RunState]int, time.Time, error)
	// BusiestWorkflows are the workflows with the most runs started since
	// in one channel, skipped ones not counted, with their runs running or
	// waiting, most first, at most n; a person's own are not among them.
	BusiestWorkflows(ctx context.Context, since time.Time, n int) ([]RunUse, error)
	// FailedInARow counts how many of the workflow's last ended runs in a
	// channel, up to n, failed, since it was last enabled or resumed; one
	// that met a limit of its agent (ErrorAgentLimit) is passed over.
	FailedInARow(ctx context.Context, workflowID, channelID uuid.UUID, n int) (int, error)
	// DueSchedule claims one enabled workflow with a schedule trigger whose
	// next time is unknown, of an older version or due at now, under the
	// workflow's lock, and calls fire with it, the due time and whether
	// that time is the current version's and passed while the workflow
	// was enabled. It stores the next time fire returns and inserts each
	// run it returns within that run's limits, as InsertRun does (one per
	// labeled channel for a workspace workflow, each its own job),
	// returning those that were added. It returns the workflow claimed, zero
	// when none was due but those of skip; with an error the one that
	// failed, whose schedule stays due, so the caller goes on past it.
	DueSchedule(ctx context.Context, now time.Time, skip []uuid.UUID, fire Fire) (uuid.UUID, []Run, error)
	// SetAccount gives the workflow its service account unless it has one,
	// and returns the one it has; ErrNotFound when the workflow is gone.
	SetAccount(ctx context.Context, workflowID, accountID uuid.UUID) (uuid.UUID, error)
	// JoinPlace records that the workflow's account joined channelID,
	// holding the workflow so its deletion waits; ErrNotFound when the
	// workflow is gone or has another account.
	JoinPlace(ctx context.Context, workflowID, accountID, channelID uuid.UUID) error
	// RetireAccount enqueues the job that retires accountID unless
	// workflowID has it (as Delete does), for one a step made but could
	// not confirm as the workflow's or could not retire itself.
	RetireAccount(ctx context.Context, accountID, workflowID uuid.UUID) error
	// HasAccount reports whether the workflow has accountID as its
	// account; false when it is gone. It holds the workflow's row while
	// it reads, so a change of the account under way is waited for.
	HasAccount(ctx context.Context, workflowID, accountID uuid.UUID) (bool, error)
	// LeavePlace forgets that an account is in channelID.
	LeavePlace(ctx context.Context, accountID, channelID uuid.UUID) error
	// InPlace runs fn while it holds the lock of workflowID's account in
	// channelID, so its joining and its leaving there take turns: one
	// finds what the other did, member and recorded place alike. fn gets
	// ctx as it came, outside the lock's transaction, so chat's calls and
	// the store's own run on their own.
	InPlace(ctx context.Context, workflowID, channelID uuid.UUID, fn func(context.Context) error) error
	// AccountPlaces returns the places an account joined.
	AccountPlaces(ctx context.Context, accountID uuid.UUID) ([]uuid.UUID, error)
	// JoinedIn returns the workspace workflows whose account joined
	// channelID.
	JoinedIn(ctx context.Context, channelID uuid.UUID) ([]Workflow, error)
	// OpenRunsIn counts a workflow's runs in channelID not ended yet.
	OpenRunsIn(ctx context.Context, workflowID, channelID uuid.UUID) (int, error)
	// RunsOf returns the runs that name a person (started them, asked,
	// wrote or joined), oldest first.
	RunsOf(ctx context.Context, userID uuid.UUID) ([]Run, error)
}

// Chat is what the module needs of conversations; *chat.Service is one.
// It acts for the caller in the context.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	// MayCreatePolls is nil when the workspace lets the caller post polls,
	// ErrForbidden otherwise.
	MayCreatePolls(ctx context.Context) error
	// OwnerIDs lists a channel's owners, checking no caller: who hears
	// that a workflow there lost its owner.
	OwnerIDs(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
}

// Accounts tells what accounts are and which are enabled; identity
// answers it.
type Accounts interface {
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
	// AccountsOf are the accounts of ids that exist, erased ones too.
	AccountsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error)
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	// PrincipalOf is the account as it would authenticate now: whether a
	// workspace workflow's enabler is still an admin, an owner still one.
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Workspaces are the workspace workflows' own part (internal/workspace):
// where chat's labels place them, what they may name, and how they are
// stored. The service asks it for scope workspace alone; nil, none is
// listed or created.
type Workspaces interface {
	// Brought are the workspace workflows the labels of c bring, as they
	// stand there (disabled where they paused there). The caller reads c.
	Brought(ctx context.Context, c chat.ChannelView) ([]Workflow, error)
	// Check is what a request of scope workspace names wrongly, and who
	// pays each agent step.
	Check(ctx context.Context, r Request, checked definition.Checked) ([]Problem, []Payer, error)
	// Insert stores w at version 1 within limit, with its own account,
	// and returns it so.
	Insert(ctx context.Context, w Workflow, limit int) (Workflow, error)
	// Save stores next over read, as Store.Update does; resume ends its
	// pause in every channel.
	Save(ctx context.Context, next, read Workflow, newVersion bool, by uuid.UUID, resume bool) error
	// EventOf is the event of w's change, to every channel its label is
	// on: chat's labels name them, checking no caller, and the event goes
	// on their own topics, which only their readers hear.
	EventOf(ctx context.Context, w Workflow) (Event, error)
	// TakenIn are the channels w's label is on that have an enabled
	// workflow of their own with w's command, which comes before w's
	// there; checking no caller, so the service counts those its caller
	// reads.
	TakenIn(ctx context.Context, w Workflow) ([]uuid.UUID, error)
}

// Audit records what people did; the audit service is one.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service is built on.
type Ports struct {
	Store      Store
	Chat       Chat
	Workspaces Workspaces
	Accounts   Accounts
	Audit      Audit
	Now        func() time.Time
	// Ceilings are the operator's (WORKFLOWS_MAX_*); DefaultCeilings when zero.
	Ceilings Limits
	// Cursors seals the admins' overview's page cursors (ListAll).
	Cursors Sealer
	// OtherCommands are the names of the slash commands the menu lists
	// before the workflows' (every other source's module.SlashCommands
	// Names), which a workflow's command may not take; nil: none.
	OtherCommands func(ctx context.Context) ([]string, error)
	// Integrations keeps the webhook tokens, signing secrets and bearer
	// tokens of the workflows' webhook triggers and calls.
	Integrations Integrations
	// DataSets are what the dataset steps fill; without them no workflow
	// names one.
	DataSets DataSets
	// Held reads the legal holds for a deletion or an erasure, which keep
	// what they cover; nil refuses both (ErrNoHolds).
	Held Holds
}

// DataSets checks and connects what a workflow's dataset steps fill; the
// datasets module answers it.
type DataSets interface {
	// CheckFill checks that the caller may fill these columns of a data
	// set: datasets.ErrInvalidInput for the columns, another refusal for
	// the data set itself.
	CheckFill(ctx context.Context, id uuid.UUID, columns []string) error
	// Connect makes a workflow the caller saved fill exactly these data
	// sets; Disconnect ends it with the workflow.
	Connect(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID) error
	Disconnect(ctx context.Context, workflowID uuid.UUID) error
}

// Holds reads the legal holds in force (chat's records.HeldScope); the
// caller holds chat's holds lock.
type Holds func(ctx context.Context) (records.HeldScope, error)

// ErrNoHolds refuses a removal when the holds cannot be read: what a
// hold keeps must never go.
var ErrNoHolds = errors.New("workflows: the legal holds are not wired; nothing is removed")
