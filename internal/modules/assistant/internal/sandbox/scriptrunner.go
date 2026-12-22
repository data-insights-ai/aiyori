// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"context"
	"errors"
	"maps"
	"path"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
)

// SandboxSetup is the time a sandbox takes to start and to take a
// skill's files, on top of its script's own limit.
const SandboxSetup = 2 * time.Minute

// maxOutput bounds what the model reads of a script, in characters.
const maxOutput = 60000

// ScriptRunner runs the sandbox runs admission started, one River job
// each, in the work role: a skill's script in a new sandbox with the
// skill's approved files, its registered CPU and memory, or a browser's
// steps (browserrun.go), stopped at its time limit. Then it
// records how the run ended, which resumes the answer that waits for
// it, starts what fits now and shows the places that changed.
type ScriptRunner struct {
	runs    SandboxRuns
	sandbox Sandbox
	skills  runs.Skills
	chat    Placer
	inputs  InputFetcher
	outputs OutputSender
	browser runs.Browser
	hooks   runs.Hooks
	// workspaces and maxWorkspace serve commands (commandrun.go).
	workspaces   Workspaces
	maxWorkspace int64
	audit        assistant.Audit
	keys         RunKeys
	proxy        ProxyCredentials
	public       string
	stops        *admission.Stops
	limits       SandboxLimits
	now          func() time.Time
}

// ScriptRunnerPorts are the ports a ScriptRunner works on.
type ScriptRunnerPorts struct {
	Runs    SandboxRuns
	Sandbox Sandbox
	Skills  runs.Skills
	Chat    Placer
	// Inputs fetch a run's input files; nil fails a run that has any.
	Inputs InputFetcher
	// Outputs give the api a run's screenshots and result files; nil
	// drops them.
	Outputs OutputSender
	// Browser is the image browser runs run in.
	Browser runs.Browser
	// Workspaces hand commands their workspaces, within MaxWorkspace
	// bytes (AI_WORKSPACE_MAX_MB); nil fails every command.
	Workspaces   Workspaces
	MaxWorkspace int64
	// Hooks give a browser run its rules on every request; nil, none.
	Hooks runs.Hooks
	// Keys get the key of a run whose person agreed that its script reads
	// the run's channel; nil fails such a run.
	Keys RunKeys
	// Proxy signs the credential that lets such a run's script reach
	// Aiyori's own address through sandbox-proxy; nil fails such a run.
	Proxy ProxyCredentials
	// PublicURL is where the script reaches Aiyori's API, through the
	// internet proxy (PUBLIC_URL).
	PublicURL string
	// Stops end a run whose answer someone stopped at once; nil runs it
	// to its end, and its result is dropped.
	Stops *admission.Stops
	// Audit records each run; nil records nothing.
	Audit assistant.Audit
	// Now is the clock, time.Now when nil.
	Now func() time.Time
}

// NewScriptRunner returns a ScriptRunner within limits.
func NewScriptRunner(p ScriptRunnerPorts, limits SandboxLimits) *ScriptRunner {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Hooks == nil {
		p.Hooks = runs.NoHooks{}
	}
	if p.Audit == nil {
		p.Audit = assistant.NoAudit{}
	}
	return &ScriptRunner{runs: p.Runs, sandbox: p.Sandbox, skills: p.Skills, chat: p.Chat, inputs: p.Inputs, audit: p.Audit, limits: limits, now: p.Now,
		outputs: p.Outputs, browser: p.Browser, hooks: p.Hooks, workspaces: p.Workspaces,
		maxWorkspace: p.MaxWorkspace, keys: p.Keys, proxy: p.Proxy, public: p.PublicURL, stops: p.Stops,
	}
}

// Run runs the started run id. retry says a job of it ran before and
// stopped: the script may have run, so it is not run twice; the run
// ends as failed. A run that is not running (ended, canceled) is left
// alone. An error is the infrastructure's, for the job to retry.
func (s *ScriptRunner) Run(ctx context.Context, id uuid.UUID, retry bool) error {
	run, err := s.runs.Run(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if run.State != SandboxRunning {
		return nil
	}
	started := s.now()
	// Stopping its answer (chat.StopAnswer) ends the sandbox at once. The
	// stop cancels the run before it cancels the watchers, so a run read
	// again after Watch is canceled if the stop came before it.
	watched, unwatch := s.stops.Watch(ctx, run.Job.ReplyID)
	defer unwatch()
	if run, err = s.runs.Run(ctx, id); errors.Is(err, assistant.ErrNotFound) || err == nil && run.State != SandboxRunning {
		return nil
	} else if err != nil {
		return err
	}
	switch {
	case retry:
		// The stopped attempt's key, if it made one, goes now.
		run.State = SandboxFailed
		s.dropKey(ctx, run)
	case run.Kind == SandboxBrowser:
		s.browse(watched, &run)
	case run.Kind == SandboxCommand:
		s.command(watched, &run)
	default:
		s.execute(watched, &run)
	}
	if watched.Err() != nil && ctx.Err() == nil {
		run.State = SandboxCanceled
	}
	run.Output = runs.Storable(run.Output)
	placings, err := s.runs.Finish(ctx, run, s.limits, s.now())
	if err != nil {
		return err
	}
	PlaceAnswers(ctx, s.chat, placings)
	s.record(ctx, run, s.now().Sub(started))
	return nil
}

// execute runs the script in a sandbox and sets how it ended: done with
// its exit code, timedOut at its limit, or failed when the skill changed
// or the sandbox could not run it.
func (s *ScriptRunner) execute(ctx context.Context, run *SandboxRun) {
	run.State = SandboxFailed
	files, err := s.skills.SkillFiles(ctx, runs.SkillCard{ID: run.SkillID, Digest: run.Digest})
	if err != nil {
		return
	}
	inputs, err := s.fetch(ctx, *run)
	if err != nil {
		return
	}
	// Deleted whatever the answer: a key the api made may have come back
	// lost (Delete is idempotent).
	defer s.dropKey(context.WithoutCancel(ctx), *run)
	granted, err := s.key(ctx, *run)
	if err != nil {
		return
	}
	env := maps.Clone(granted.env)
	if len(run.OutputNames) > 0 {
		if env == nil {
			env = map[string]string{}
		}
		env[EnvOutput] = OutputDir
	}
	res, ok := s.inSandbox(ctx, run, SandboxSpec{
		Files: files, Command: command(run.Script, run.Args), Inputs: inputs, Env: env, ProxyAuth: granted.proxy,
		Collect: outputPaths(run.OutputNames),
	})
	if ok {
		run.ExitCode, run.Output = res.ExitCode, cutOutput(withoutKey(res.Output, granted.secrets))
		run.Outputs = s.sendOutputs(ctx, *run, res.Files)
	}
}

// inSandbox runs spec for run in a new sandbox of its network and server,
// with what it needs, stopped at its time limit, and sets how it ended:
// done, or timedOut at its limit. ok is false when the sandbox could not
// run it; the run stays failed.
func (s *ScriptRunner) inSandbox(ctx context.Context, run *SandboxRun, spec SandboxSpec) (SandboxResult, bool) {
	runCtx, cancel := context.WithTimeout(ctx, run.Resources.Timeout+SandboxSetup)
	defer cancel()
	spec.RunID, spec.Network, spec.Slot, spec.Resources = run.ID, run.Network, run.Slot, run.Resources
	res, err := s.sandbox.Run(runCtx, spec)
	switch {
	case err != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded):
		run.State = SandboxTimedOut
	case err != nil:
		return SandboxResult{}, false
	case res.TimedOut:
		run.State = SandboxTimedOut
	default:
		run.State = SandboxDone
	}
	return res, true
}

// Sweep starts what fits now and shows the places that changed: a run
// that ended without a job admitting after it, or capacity configured
// anew, is not left waiting.
func (s *ScriptRunner) Sweep(ctx context.Context) error {
	placings, err := s.runs.Admit(ctx, s.limits, s.now())
	PlaceAnswers(ctx, s.chat, placings)
	return err
}

// interpreters run a script by its extension; any other is run as it
// is, by its "#!" line.
var interpreters = map[string]string{
	".py": "python3", ".sh": "sh", ".bash": "bash", ".js": "node", ".mjs": "node", ".cjs": "node",
	".rb": "ruby", ".pl": "perl", ".php": "php",
}

// command is the argv of a script with its arguments, relative to the
// skill's folder.
func command(script string, args []string) []string {
	argv := []string{"./" + script}
	if interpreter, ok := interpreters[strings.ToLower(path.Ext(script))]; ok {
		argv = []string{interpreter, script}
	}
	return append(argv, args...)
}

// cutOutput bounds what a script wrote, keeping its end, where errors
// and results usually are.
func cutOutput(s string) string {
	r := []rune(s)
	if len(r) <= maxOutput {
		return s
	}
	return "[cut: the output was longer]\n" + string(r[len(r)-maxOutput:])
}

// record audits a run by ids, the script's path, what it needed and how
// it ended, never its arguments or output (docs/explanation/agent-tools.md).
func (s *ScriptRunner) record(ctx context.Context, run SandboxRun, took time.Duration) {
	switch run.Kind {
	case SandboxBrowser:
		s.recordBrowser(ctx, run, took)
		return
	case SandboxCommand:
		s.recordCommand(ctx, run, took)
		return
	}
	outcome := audit.OutcomeSuccess
	if run.State != SandboxDone {
		outcome = audit.OutcomeFailure
	}
	j := run.Job
	s.audit.Record(ctx, audit.Entry{
		Action: audit.SkillScriptRun, Target: "skills/" + run.SkillID.String(), Actor: j.AssistantID, Outcome: outcome,
		Details: map[string]string{
			"requestedBy": j.RequestedBy.String(), "channel": j.ChannelID.String(), "reply": j.ReplyID.String(), audit.Run: j.ReplyID.String(),
			"digest": run.Digest, "script": run.Script, "network": run.Network, "ended": string(run.State),
			"exitCode": strconv.Itoa(run.ExitCode), "cpu": strconv.Itoa(run.Resources.CPUMillis) + "m",
			"memory": strconv.Itoa(run.Resources.MemoryMiB) + "Mi", "timeout": run.Resources.Timeout.String(), "took": took.Round(time.Millisecond).String(),
			"inputs": joinIDs(run.Inputs), "api": strconv.FormatBool(run.API()),
		},
	})
}
