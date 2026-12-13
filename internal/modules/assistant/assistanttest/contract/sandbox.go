// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// SandboxRuns keep the runs in sandboxes: the work role queues, admits
// and finishes them, the api's internal routes read a running one.
type SandboxRuns interface {
	sandbox.SandboxRuns
	sandbox.InputRuns
	sandbox.KeyRuns
	sandbox.OutputRuns
	workfiles.CommandRuns
}

// sandboxCases are what the sandbox runs' store holds of the runs.
var sandboxCases = cases{
	{"a queued run starts when a server is free and its confirmation is decided as it ends", admittedRuns},
	{"a stopped answer's runs are canceled", canceledRuns},
	{"a running run tells the internal routes who asked, its key and its files", runningRuns},
}

// oneServer runs one run at a time.
var oneServer = sandbox.SandboxLimits{
	Servers: map[string]int{string(skills.Offline): 1}, Capacity: runs.Resources{CPUMillis: 4000, MemoryMiB: 8192},
	PerPerson: 10, PerChannel: 10, PerTemplate: 10, MaxWait: time.Hour,
}

// queue asks ada's sandbox confirmation of a script run in a new reply at
// minute and queues the run.
func queue(t *testing.T, s Stores, ada uuid.UUID, kind sandbox.SandboxKind, minute int) (sandbox.SandboxRun, []sandbox.Placing) {
	t.Helper()
	c := confirmation(ada, minute, 50)
	c.Kind, c.HookID = runs.ConfirmationSandbox, uuid.UUID{}
	run := sandbox.SandboxRun{ID: uuid.NewV7(), ConfirmationID: c.ID, Job: c.Job, CallID: c.Call.ID, Kind: kind, SkillID: uuid.NewV7(),
		Digest: skills.Digest(skillFiles("script")), Script: "run.sh", Args: []string{"--all"}, Inputs: []uuid.UUID{uuid.NewV7()},
		Network: string(skills.Offline), Resources: runs.DefaultResources, OutputNames: []string{"report.csv"}}
	placings := must(s.Sandboxes.Queue(t.Context(), c, run, oneServer, at(minute)))(t)
	return run, placings
}

func admittedRuns(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	first, placings := queue(t, s, ada, sandbox.SandboxScript, 1)
	if len(placings) != 1 || placings[0] != (sandbox.Placing{RunID: first.ID, ReplyID: first.Job.ReplyID, AssistantID: first.Job.AssistantID}) {
		t.Errorf("the first starts: %+v", placings)
	}
	got := must(s.Sandboxes.Run(ctx, first.ID))(t)
	if got.State != sandbox.SandboxRunning || got.Slot != 0 || got.StartedAt == nil || !got.StartedAt.Equal(at(1)) || got.Kind != sandbox.SandboxScript ||
		got.Job.ReplyID != first.Job.ReplyID || got.Script != "run.sh" || !equalStrings(got.Args, "--all") || !equalIDs(got.Inputs, first.Inputs...) ||
		got.Resources != runs.DefaultResources || !equalStrings(got.OutputNames, "report.csv") {
		t.Errorf("running: %+v", got)
	}
	second, placings := queue(t, s, ada, sandbox.SandboxScript, 2)
	if len(placings) != 1 || placings[0].RunID != second.ID || placings[0].Place != 1 {
		t.Errorf("the second waits first in line: %+v", placings)
	}
	if got := must(s.Sandboxes.Run(ctx, second.ID))(t); got.State != sandbox.SandboxQueued {
		t.Errorf("queued: %+v", got)
	}
	if _, err := s.Sandboxes.Result(ctx, first.Job.ReplyID, first.CallID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a running run's result: %v", err)
	}
	ended := got
	ended.State, ended.ExitCode, ended.Output, ended.Outputs = sandbox.SandboxDone, 0, "42 rows", []uuid.UUID{uuid.NewV7()}
	ended.ID, ended.ConfirmationID, ended.Job = first.ID, first.ConfirmationID, first.Job
	placings = must(s.Sandboxes.Finish(ctx, ended, oneServer, at(3)))(t)
	if len(placings) != 1 || placings[0].RunID != second.ID || placings[0].Place != 0 {
		t.Errorf("the second starts: %+v", placings)
	}
	result := must(s.Sandboxes.Result(ctx, first.Job.ReplyID, first.CallID))(t)
	if result.ID != first.ID || result.State != sandbox.SandboxDone || result.Output != "42 rows" || !equalIDs(result.Outputs, ended.Outputs...) ||
		result.FinishedAt == nil || !result.FinishedAt.Equal(at(3)) {
		t.Errorf("the result: %+v", result)
	}
	if c := must(s.Confirmations.Confirmation(ctx, first.ConfirmationID))(t); c.State != runs.ConfirmationConfirmed || !c.DecidedAt.Equal(at(3)) {
		t.Errorf("its confirmation is decided: %+v", c)
	}
	if got := must(s.Sandboxes.Finish(ctx, ended, oneServer, at(4)))(t); len(got) != 0 {
		t.Errorf("finished twice: %+v", got)
	}
	if got := must(s.Sandboxes.Admit(ctx, oneServer, at(5)))(t); len(got) != 0 {
		t.Errorf("nothing to admit: %+v", got)
	}
}

func canceledRuns(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	running, _ := queue(t, s, ada, sandbox.SandboxScript, 1)
	waiting, _ := queue(t, s, ada, sandbox.SandboxScript, 2)
	third, _ := queue(t, s, ada, sandbox.SandboxScript, 3)
	placings := must(s.Sandboxes.Cancel(ctx, running.Job.ReplyID, oneServer, at(4)))(t)
	if len(placings) != 2 || placings[0].RunID != waiting.ID || placings[0].Place != 0 || placings[1].RunID != third.ID || placings[1].Place != 1 {
		t.Errorf("the next starts, the one after moves up: %+v", placings)
	}
	if got := must(s.Sandboxes.Run(ctx, running.ID))(t); got.State != sandbox.SandboxCanceled || !got.FinishedAt.Equal(at(4)) {
		t.Errorf("canceled: %+v", got)
	}
	if got := must(s.Sandboxes.Run(ctx, third.ID))(t); got.State != sandbox.SandboxQueued {
		t.Errorf("another answer's run waits on: %+v", got)
	}
	if _, err := s.Sandboxes.Run(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown run: %v", err)
	}
}

func runningRuns(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	asking := confirmation(ada, 1, 50)
	asking.ReadsChannel = true
	read := ask(t, s, asking)
	c := confirmation(ada, 2, 50)
	c.Kind, c.HookID, c.Job = runs.ConfirmationSandbox, uuid.UUID{}, read.Job
	run := sandbox.SandboxRun{ID: uuid.NewV7(), ConfirmationID: c.ID, CallID: read.Call.ID, Kind: sandbox.SandboxScript, SkillID: uuid.NewV7(),
		Digest: skills.Digest(skillFiles("script")), Script: "run.sh", Inputs: []uuid.UUID{uuid.NewV7()}, ReadConfirmation: read.ID,
		Network: string(skills.Offline), Resources: runs.DefaultResources, OutputNames: []string{"report.csv"}}
	if !must(s.Confirmations.Decide(ctx, read, runs.ConfirmationConfirmed, true, at(2)))(t) {
		t.Fatal("not decided")
	}
	must(s.Sandboxes.Queue(ctx, c, run, oneServer, at(3)))(t)
	asker := sandbox.RunAsker{RequestedBy: ada, KeyID: read.Job.KeyID, ChannelID: read.Job.ChannelID}
	if got := must(s.Sandboxes.InputOf(ctx, run.ID, run.Inputs[0]))(t); got != asker {
		t.Errorf("an input's asker: %+v", got)
	}
	if _, err := s.Sandboxes.InputOf(ctx, run.ID, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a file not its input: %v", err)
	}
	got := must(s.Sandboxes.KeyRun(ctx, run.ID))(t)
	if got != (sandbox.KeyRun{RequestedBy: ada, KeyID: asker.KeyID, ChannelID: asker.ChannelID, Timeout: time.Minute}) {
		t.Errorf("its key: %+v", got)
	}
	claim := must(s.Sandboxes.ClaimOutput(ctx, run.ID, sandbox.OutputFile{Name: "report.csv"}, 1))(t)
	if claim != (sandbox.OutputClaim{Kind: sandbox.SandboxScript, ReplyID: read.Job.ReplyID, AssistantID: read.Job.AssistantID}) {
		t.Errorf("its output: %+v", claim)
	}
	if _, err := s.Sandboxes.ClaimOutput(ctx, run.ID, sandbox.OutputFile{Name: "report.csv"}, 1); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("one past its files: %v", err)
	}
	if _, err := s.Sandboxes.ClaimOutput(ctx, run.ID, sandbox.OutputFile{Name: "other.csv"}, 3); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a file it may not give: %v", err)
	}
	if _, err := s.Sandboxes.CommandRunOf(ctx, run.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a script is no command: %v", err)
	}
	command, _ := queue(t, s, ada, sandbox.SandboxCommand, 4)
	must(s.Sandboxes.Cancel(ctx, read.Job.ReplyID, oneServer, at(5)))(t)
	commandRun := must(s.Sandboxes.CommandRunOf(ctx, command.ID))(t)
	if commandRun != (workfiles.CommandRun{ReplyID: command.Job.ReplyID, AssistantID: command.Job.AssistantID, RequestedBy: ada}) {
		t.Errorf("a running command: %+v", commandRun)
	}
	if _, err := s.Sandboxes.InputOf(ctx, run.ID, run.Inputs[0]); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a canceled run's input: %v", err)
	}
}

// equalStrings says whether got holds want in that order.
func equalStrings(got []string, want ...string) bool { return slices.Equal(got, want) }
