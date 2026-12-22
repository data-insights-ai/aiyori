// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// Workspaces hand a running command its workspace and take back what it
// changed, through the api (workfiles/routes.Client): the work role holds
// no storage key (docs/explanation/agent-tools.md#the-workspace).
type Workspaces interface {
	Contents(ctx context.Context, sandboxRunID uuid.UUID) ([]workfiles.Content, error)
	Apply(ctx context.Context, sandboxRunID uuid.UUID, puts []workfiles.Content, removes []string) error
}

// bundlePath is where the wrapper leaves the workspace as a tar archive.
const bundlePath = "/tmp/aiyori-workspace.tar"

// commandStop is how long before the sandbox's own limit the wrapper
// stops a command, so the workspace is still read back.
const commandStop = 10 * time.Second

// timedOutCode is the exit code of timeout(1) for a command it stopped.
const timedOutCode = 124

// commandWrapper runs a command ($1) as nobody in a writable copy of the
// workspace, which execd put in /workspace/skill as files the command may
// not change, stops it after $2 seconds (TERM, then KILL), and leaves the
// copy as a tar archive whether the command ended or was stopped. It
// needs sh, cp, tar and timeout (busybox or coreutils).
const commandWrapper = `w=/tmp/workspace
mkdir -p "$w" || exit 125
if [ -d /workspace/skill ]; then cp -R /workspace/skill/. "$w"/ || exit 125; fi
cd "$w" || exit 125
timeout -k 5 "$2" sh -c "$1"
code=$?
cd / && tar -cf ` + bundlePath + ` -C "$w" . 2>/dev/null
exit $code`

// command runs a command over a copy of its conversation's workspace and
// puts back what it left there, within the workspace's bounds. It sets
// how it ended: done with its exit code, timedOut when the wrapper or
// the sandbox stopped it, or failed when the workspace could not be read
// or the sandbox not run it.
func (s *ScriptRunner) command(ctx context.Context, run *SandboxRun) {
	run.State = SandboxFailed
	if s.workspaces == nil || len(run.Args) != 1 {
		return
	}
	before, err := s.workspaces.Contents(ctx, run.ID)
	if err != nil {
		return
	}
	inputs, err := s.fetch(ctx, *run)
	if err != nil {
		return
	}
	files := make([]runs.SandboxFile, len(before))
	for i, f := range before {
		files[i] = runs.SandboxFile{Path: f.Path, Content: f.Content}
	}
	stop := max(run.Resources.Timeout-commandStop, time.Second)
	res, ok := s.inSandbox(ctx, run, SandboxSpec{
		Files: files, Inputs: inputs, Dir: "/tmp",
		Command: []string{"sh", "-c", commandWrapper, "aiyori-run", run.Args[0], strconv.Itoa(int(stop.Seconds()))},
		Env:     map[string]string{"HOME": "/tmp/workspace"},
		Collect: []string{bundlePath}, CollectLimit: s.maxWorkspace + workfiles.MaxFiles*2048,
	})
	if !ok {
		return
	}
	run.ExitCode = res.ExitCode
	if res.ExitCode == timedOutCode {
		run.State = SandboxTimedOut
	}
	run.Output = cutOutput(res.Output) + s.keep(ctx, *run, before, res.Files)
}

// keep puts back what the command changed and says what became of the
// workspace, for the model.
func (s *ScriptRunner) keep(ctx context.Context, run SandboxRun, before []workfiles.Content, collected []runs.SandboxFile) string {
	i := slices.IndexFunc(collected, func(f runs.SandboxFile) bool { return f.Path == bundlePath })
	if i < 0 {
		return "\n[workspace: it could not be read back from the sandbox; it is as it was.]"
	}
	after, skipped, err := workfiles.ReadBundle(collected[i].Content, s.maxWorkspace)
	if errors.Is(err, workfiles.ErrFull) {
		return fmt.Sprintf("\n[workspace: what the command left is over its bounds (%d files, %d MiB a file, %d MiB in all); it is as it was.]",
			workfiles.MaxFiles, workfiles.MaxFileBytes>>20, s.maxWorkspace>>20)
	}
	if err != nil {
		return "\n[workspace: what the command left could not be read; it is as it was.]"
	}
	puts, removes := workfiles.Diff(before, after)
	note := ""
	if skipped > 0 {
		note = fmt.Sprintf(" %d links or special files were left out.", skipped)
	}
	if len(puts) == 0 && len(removes) == 0 {
		return "\n[workspace: unchanged." + note + "]"
	}
	if err := s.workspaces.Apply(ctx, run.ID, puts, removes); err != nil {
		return "\n[workspace: the changes could not be kept (over its bounds, the answer is held for the person who asked, or it ended); it is as it was.]"
	}
	changed := make([]string, len(puts))
	for k, f := range puts {
		changed[k] = f.Path
	}
	return fmt.Sprintf("\n[workspace: %d files written (%s), %d removed.%s]", len(puts), cutList(changed), len(removes), note)
}

// cutList names at most 20 paths.
func cutList(paths []string) string {
	if len(paths) > 20 {
		return strings.Join(paths[:20], ", ") + ", …"
	}
	return strings.Join(paths, ", ")
}

// recordCommand audits a command by ids, its digest, network, what it
// needed and how it ended, never its text or output (docs/explanation/agent-tools.md).
func (s *ScriptRunner) recordCommand(ctx context.Context, run SandboxRun, took time.Duration) {
	outcome := audit.OutcomeSuccess
	if run.State != SandboxDone {
		outcome = audit.OutcomeFailure
	}
	j := run.Job
	s.audit.Record(ctx, audit.Entry{
		Action: audit.CommandRun, Target: "assistants/" + j.AssistantID.String(), Actor: j.AssistantID, Outcome: outcome,
		Details: map[string]string{
			"requestedBy": j.RequestedBy.String(), "channel": j.ChannelID.String(), "reply": j.ReplyID.String(), audit.Run: j.ReplyID.String(),
			"digest": run.Digest, "network": run.Network, "ended": string(run.State), "exitCode": strconv.Itoa(run.ExitCode),
			"cpu": strconv.Itoa(run.Resources.CPUMillis) + "m", "memory": strconv.Itoa(run.Resources.MemoryMiB) + "Mi",
			"timeout": run.Resources.Timeout.String(), "took": took.Round(time.Millisecond).String(), "inputs": joinIDs(run.Inputs),
		},
	})
}
