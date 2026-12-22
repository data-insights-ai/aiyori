// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package sandbox runs skills' scripts and browsers apart from the api: the
// ports and bounds of sandbox runs, the script runner with its inputs,
// outputs and keys, and the records of runs. Its adapters live below it
// (README.md); proxy and docker are security boundaries of their own.
package sandbox

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// SandboxLimits bound the sandboxes (SANDBOX_*): how many servers run
// sandboxes per network, one sandbox at a time each, so no sandbox ever
// shares its network with another (docs/explanation/agent-tools.md) and a skill declaring a
// network without one is never run; the CPU and memory of all that run
// at once (Capacity's Timeout is unused); how many runs one person, one
// channel and one skill have going; and how long a run may wait in the
// queue before its answer fails as timedOut.
type SandboxLimits struct {
	Servers     map[string]int
	Capacity    runs.Resources
	PerPerson   int
	PerChannel  int
	PerTemplate int
	MaxWait     time.Duration
}

// Fits reports whether a run of r fits the capacity at all; one that
// does not would wait for ever.
func (l SandboxLimits) Fits(r runs.Resources) bool {
	return r.CPUMillis <= l.Capacity.CPUMillis && r.MemoryMiB <= l.Capacity.MemoryMiB
}

// SandboxLoad is a run as admission sees it: whether it runs and on
// which server of its network (Slot), who asked, where, from which
// skill, and what it needs.
type SandboxLoad struct {
	ID        uuid.UUID
	Running   bool
	Network   string
	Slot      int
	Person    uuid.UUID
	Channel   uuid.UUID
	Template  uuid.UUID
	Resources runs.Resources
}

// Admission is what Admit decided: the queued runs that start now, each
// with the server of its network it runs on, and the places of the
// others, 1 for the next.
type Admission struct {
	Start  map[uuid.UUID]int
	Places map[uuid.UUID]int
}

// admitting is the state of one admission: what runs and where.
type admitting struct {
	used      runs.Resources
	people    map[uuid.UUID]int
	channels  map[uuid.UUID]int
	templates map[uuid.UUID]int
	busy      map[string]map[int]bool
}

func (a *admitting) take(r SandboxLoad) {
	a.used.CPUMillis += r.Resources.CPUMillis
	a.used.MemoryMiB += r.Resources.MemoryMiB
	a.people[r.Person]++
	a.channels[r.Channel]++
	a.templates[r.Template]++
	if a.busy[r.Network] == nil {
		a.busy[r.Network] = map[int]bool{}
	}
	a.busy[r.Network][r.Slot] = true
}

// free returns a server of network that runs no sandbox, or -1.
func (a *admitting) free(network string, servers int) int {
	for slot := range servers {
		if !a.busy[network][slot] {
			return slot
		}
	}
	return -1
}

// Admit decides which queued runs of open (running and queued, oldest
// first) start within l, each on a server of its network that runs no
// other sandbox. A run whose person, channel or skill has its runs
// going, or whose network has no free server, waits without holding up
// the others; a run that does not fit the capacity left stops
// admission, so a large run is not overtaken for ever by small ones.
func Admit(open []SandboxLoad, l SandboxLimits) Admission {
	a := &admitting{people: map[uuid.UUID]int{}, channels: map[uuid.UUID]int{}, templates: map[uuid.UUID]int{}, busy: map[string]map[int]bool{}}
	for _, r := range open {
		if r.Running {
			a.take(r)
		}
	}
	out := Admission{Start: map[uuid.UUID]int{}, Places: map[uuid.UUID]int{}}
	full := false
	for _, r := range open {
		if r.Running {
			continue
		}
		slot := a.free(r.Network, l.Servers[r.Network])
		mine := a.people[r.Person] >= l.PerPerson || a.channels[r.Channel] >= l.PerChannel || a.templates[r.Template] >= l.PerTemplate
		fits := a.used.CPUMillis+r.Resources.CPUMillis <= l.Capacity.CPUMillis && a.used.MemoryMiB+r.Resources.MemoryMiB <= l.Capacity.MemoryMiB
		if full || mine || slot < 0 || !fits {
			full = full || (!mine && slot >= 0 && !fits)
			out.Places[r.ID] = len(out.Places) + 1
			continue
		}
		r.Slot = slot
		a.take(r)
		out.Start[r.ID] = slot
	}
	return out
}

// SandboxState is where a run of a script is.
type SandboxState string

// The states of a sandbox run.
const (
	SandboxQueued   SandboxState = "queued"
	SandboxRunning  SandboxState = "running"
	SandboxDone     SandboxState = "done"
	SandboxTimedOut SandboxState = "timedOut"
	SandboxFailed   SandboxState = "failed"
	SandboxCanceled SandboxState = "canceled"
)

// SandboxKind is what a sandbox run runs.
type SandboxKind string

// The kinds: a skill's script, a browser (browser.go) or a command over
// the conversation's workspace (commandrun.go, docs/explanation/agent-tools.md#the-workspace).
const (
	SandboxScript  SandboxKind = "script"
	SandboxBrowser SandboxKind = "browser"
	SandboxCommand SandboxKind = "command"
)

// SandboxRun is one run in a sandbox for a tool call of an answer: the
// confirmation of kind sandbox its answer waits on, the call, a skill's
// script or a browser's steps, what it needs and how it ended. Job is
// its answer's, from the confirmation. A browser run names the browser
// as its skill (BrowserTemplate), the image's digest and the script
// "browser".
type SandboxRun struct {
	ID             uuid.UUID
	ConfirmationID uuid.UUID
	Job            chat.AnswerJob
	CallID         string
	Kind           SandboxKind
	SkillID        uuid.UUID
	Digest         string
	Script         string
	Args           []string
	// Steps are a browser run's, in place of Args; Confirmed says the
	// person said yes to them, which lets the browser reach hosts the
	// steps do not navigate to (browse.mjs).
	Steps     []runs.BrowserStep
	Confirmed bool
	// Inputs are files of its conversation the script gets in
	// /workspace/input (inputs.go).
	Inputs []uuid.UUID
	// ReadConfirmation is the person's confirmation that let the script
	// read the run's channel through a key made for this run (docs/explanation/agent-tools.md);
	// zero for a run without a key. The api checks it again for the key.
	ReadConfirmation uuid.UUID
	Network          string
	// Slot is the server of its network it runs on, from admission.
	Slot      int
	Resources runs.Resources
	State     SandboxState
	ExitCode  int
	Output    string
	// OutputNames are the files a script writes in OutputDir that its
	// call asked for as its result; Outputs are the files a run attached
	// to its answer (a browser's screenshots, a script's results): chat's
	// attachment ids.
	OutputNames []string
	Outputs     []uuid.UUID
	QueuedAt    time.Time
	StartedAt   *time.Time
	FinishedAt  *time.Time
}

// Placing is a change of where a run is: its place in the queue, or 0
// once it runs; its answer shows it.
type Placing struct {
	RunID       uuid.UUID
	ReplyID     uuid.UUID
	AssistantID uuid.UUID
	Place       int
}

// SandboxRuns keeps the runs of scripts and admits them;
// internal/modules/assistant/internal/postgres implements it, one admission at a time
// across processes. Each method that changes what runs returns the
// placings that changed.
type SandboxRuns interface {
	// Queue stores c, a confirmation of kind sandbox, with its run, and
	// admits what fits, enqueuing the job of each run it starts.
	Queue(ctx context.Context, c runs.Confirmation, run SandboxRun, l SandboxLimits, at time.Time) ([]Placing, error)
	// Run returns a run; ErrNotFound when there is none.
	Run(ctx context.Context, id uuid.UUID) (SandboxRun, error)
	// Result returns the ended run of a reply's tool call; ErrNotFound
	// when none ended.
	Result(ctx context.Context, replyID uuid.UUID, callID string) (SandboxRun, error)
	// Finish records how a running run ended and, if its answer still
	// waits on it, decides its confirmation and enqueues the answer's job
	// to resume; then it admits what fits.
	Finish(ctx context.Context, run SandboxRun, l SandboxLimits, at time.Time) ([]Placing, error)
	// Cancel ends the queued and running runs of a stopped answer as
	// canceled, then admits what fits.
	Cancel(ctx context.Context, replyID uuid.UUID, l SandboxLimits, at time.Time) ([]Placing, error)
	// Admit admits what fits now (the sweep).
	Admit(ctx context.Context, l SandboxLimits, at time.Time) ([]Placing, error)
}

// SandboxSpec is one run in a sandbox: the files of its skill, the
// command (argv, relative paths in the skill's folder), the network its
// skill declared (offline or internet; docs/explanation/agent-tools.md), the server of that
// network admission chose (Slot) and what it needs. The
// sandbox is removed after the run.
type SandboxSpec struct {
	RunID uuid.UUID
	// Image runs the sandbox in place of the server's; the docker proxy
	// lets only the allowed ones run.
	Image   string
	Files   []runs.SandboxFile
	Command []string
	// Inputs go to /workspace/input, by their names.
	Inputs []runs.SandboxFile
	// ProxyAuth ("user:password") goes into the proxy URLs of this command
	// alone: the credential of a run that reaches Aiyori's own address.
	ProxyAuth string
	// Env is the command's own environment, never the container's: the
	// run's key and where to use it (EnvURL, EnvKey), or nil.
	Env       map[string]string
	Network   string
	Slot      int
	Resources runs.Resources
	// Collect are files the command writes, read after it ended, by
	// their absolute paths in the sandbox; a missing one is left out.
	Collect []string
	// CollectLimit bounds each collected file; 8 MiB when 0. Dir is where
	// the command runs, the skill's folder when empty; a command run
	// (docs/explanation/agent-tools.md#the-workspace) runs in /tmp, as its workspace may be empty.
	CollectLimit int64
	Dir          string
}

// SandboxResult is how a command ended: its exit code, what it wrote to
// stdout and stderr together (bounded), and whether it was stopped at
// its time limit, and the files of Collect it found.
type SandboxResult struct {
	ExitCode int
	Output   string
	TimedOut bool
	Files    []runs.SandboxFile
}

// Sandbox runs a command in a new sandbox and removes the sandbox after
// it (docs/explanation/agent-tools.md); internal/modules/assistant/internal/sandbox/opensandbox implements it on
// OpenSandbox with gVisor. An error is the infrastructure's.
type Sandbox interface {
	Run(ctx context.Context, s SandboxSpec) (SandboxResult, error)
}

// API reports whether the run gets a key to read its channel.
func (r SandboxRun) API() bool { return r.ReadConfirmation != (uuid.UUID{}) }

// The bounds of a script's input files: how many, and their bytes
// together, which the sandbox holds while the run runs.
const (
	MaxInputs     = 10
	MaxInputBytes = 25 << 20
)

// ErrInputs is the model's to read: a file is not one of this
// conversation's, is not ready, or the files are too many or too large.
var ErrInputs = errors.New("the files are not ready files of this conversation within the bounds")

// MaxRunFiles is how many files one run gives its answer: a browser's
// screenshots or a script's results (sandbox_runs.outputs).
const MaxRunFiles = 3

// OutputDir is where a script writes the files that come back as its
// result, EnvOutput the variable of its command that names it. The script
// makes the folder; only the names its call asked for are read back.
const (
	OutputDir = "/tmp/output"
	EnvOutput = "AIYORI_OUTPUT_DIR"
)

// OutputNamePattern is a result file's name: one plain file name, no
// folder, no dot first.
const OutputNamePattern = `^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`

var outputName = regexp.MustCompile(OutputNamePattern)

// ValidOutputs reports whether names are result files a call may ask for:
// at most MaxRunFiles plain names, each once.
func ValidOutputs(names []string) bool {
	if len(names) > MaxRunFiles {
		return false
	}
	for i, n := range names {
		if !outputName.MatchString(n) || slices.Index(names, n) < i {
			return false
		}
	}
	return true
}

// Placer shows a run's place in the queue on its answer; chat answers it.
type Placer interface {
	PlaceAnswer(ctx context.Context, replyID uuid.UUID, place int) error
}

// PlaceAnswers shows each placing on its answer, as its assistant. A
// place that cannot be shown is only late: the next change shows it.
func PlaceAnswers(ctx context.Context, chats Placer, placings []Placing) {
	for _, pl := range placings {
		_ = chats.PlaceAnswer(assistant.AsAssistant(ctx, pl.AssistantID), pl.ReplyID, pl.Place)
	}
}
