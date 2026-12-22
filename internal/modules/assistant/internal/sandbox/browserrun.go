// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/browser"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// BrowseDriver runs a browser run's steps in its sandbox through
// Playwright MCP, each in a new profile in memory.
//
//go:embed browse.mjs
var BrowseDriver []byte

// browserResults is the folder in the sandbox the driver writes to.
const browserResults = "/tmp/browser/result"

// maxStoredOutput bounds what a run stores of its output, in characters
// (sandbox_runs.output).
const maxStoredOutput = 65536

// OutputSender gives the api a file a running sandbox run made, which the
// api stores as the run's assistant and attaches to the run's answer
// (docs/explanation/agent-tools.md): the work role holds no storage key. It returns the
// attachment's id; internal/app implements it over mutual TLS.
type OutputSender interface {
	Output(ctx context.Context, runID uuid.UUID, name string, content []byte) (uuid.UUID, error)
}

// browse runs the browser's steps in a new sandbox of the browser image
// on its internet server and sets how it ended, what each step returned
// and the screenshots the api attached to the answer.
func (s *ScriptRunner) browse(ctx context.Context, run *SandboxRun) {
	run.State = SandboxFailed
	steps, err := json.Marshal(run.Steps)
	if err != nil || s.browser.Image == "" {
		return
	}
	gate, err := s.gate(ctx, *run)
	if err != nil {
		return
	}
	collect := []string{browserResults + "/result.json"}
	for i := range runs.MaxScreenshots {
		collect = append(collect, browserResults+"/"+shotName(i+1))
	}
	res, ok := s.inSandbox(ctx, run, SandboxSpec{
		Image:   s.browser.Image,
		Files:   []runs.SandboxFile{{Path: "browse.mjs", Content: BrowseDriver}, {Path: "steps.json", Content: steps}, {Path: "gate.json", Content: gate}},
		Command: []string{"node", "browse.mjs"},
		Collect: collect,
	})
	if ok {
		run.ExitCode = res.ExitCode
		run.Output, run.Outputs = s.browserResult(ctx, run.ID, res.Files)
	}
}

// gate is what the driver's proxy applies to every request of the
// browser (browse.mjs): the run's rules on use_browser as they are now,
// and the hosts its call named, which the person may have confirmed.
func (s *ScriptRunner) gate(ctx context.Context, run SandboxRun) ([]byte, error) {
	chain, err := s.hooks.Chain(ctx, runs.HookScopeOf(run.Job))
	if err != nil {
		return nil, err
	}
	g := browserGate(chain.Gate(runs.BrowserTool))
	return json.Marshal(map[string]any{"denyAll": g.DenyAll, "rules": g.Rules, "hosts": browser.NavigatedHosts(run.Steps), "confirmed": run.Confirmed})
}

func shotName(n int) string { return "shot-" + strconv.Itoa(n) + ".jpeg" }

// browserResult reads what the driver wrote, which is the sandbox's and
// so untrusted: only the files it was asked for, screenshots only as
// JPEG, texts bounded. Each screenshot goes to the api, which attaches
// it to the answer; one it refuses is left out.
func (s *ScriptRunner) browserResult(ctx context.Context, runID uuid.UUID, files []runs.SandboxFile) (string, []uuid.UUID) {
	content := func(name string) []byte {
		i := slices.IndexFunc(files, func(f runs.SandboxFile) bool { return f.Path == browserResults+"/"+name })
		if i < 0 {
			return nil
		}
		return files[i].Content
	}
	var result struct {
		Steps []runs.BrowserDone `json:"steps"`
		Error string             `json:"error"`
	}
	if json.Unmarshal(content("result.json"), &result) != nil || result.Error != "" {
		return "", nil
	}
	steps := result.Steps[:min(len(result.Steps), runs.MaxBrowserSteps)]
	var outputs []uuid.UUID
	// Each file it was asked for once, so a step list naming one shot
	// many times attaches it once, and at most assistant.MaxScreenshots in all.
	unused := shotNames()
	for i, step := range steps {
		shot := content(step.Screenshot)
		steps[i].Screenshot = ""
		k := slices.Index(unused, step.Screenshot)
		if k < 0 || len(outputs) >= runs.MaxScreenshots || !bytes.HasPrefix(shot, jpegMagic) || s.outputs == nil {
			continue
		}
		unused = slices.Delete(unused, k, k+1)
		id, err := s.outputs.Output(ctx, runID, "screenshot-"+strconv.Itoa(len(outputs)+1)+".jpeg", shot)
		if err != nil {
			steps[i].Text += "\n[The screenshot could not be attached.]"
			continue
		}
		steps[i].Screenshot = id.String()
		outputs = append(outputs, id)
	}
	return storedSteps(steps), outputs
}

func shotNames() []string {
	names := make([]string, runs.MaxScreenshots)
	for i := range names {
		names[i] = shotName(i + 1)
	}
	return names
}

// storedSteps encodes the steps within maxStoredOutput, cutting each
// step's text to an equal share, keeping its start, where a page's
// heading and main content are.
func storedSteps(steps []runs.BrowserDone) string {
	for share := maxOutput / max(len(steps), 1); share > 0; share /= 2 {
		cut := slices.Clone(steps)
		for i := range cut {
			if r := []rune(cut[i].Text); len(r) > share {
				cut[i].Text = string(r[:share]) + "\n[cut: the page was longer]"
			}
		}
		encoded, err := json.Marshal(cut)
		if err == nil && len([]rune(string(encoded))) <= maxStoredOutput {
			return string(encoded)
		}
	}
	return "[]"
}

// recordBrowser audits a browser run by ids, the hosts it navigated to,
// how many steps it took, how it ended and the screenshots it attached,
// never what it typed or read (docs/explanation/agent-tools.md).
func (s *ScriptRunner) recordBrowser(ctx context.Context, run SandboxRun, took time.Duration) {
	outcome := audit.OutcomeSuccess
	if run.State != SandboxDone {
		outcome = audit.OutcomeFailure
	}
	j := run.Job
	s.audit.Record(ctx, audit.Entry{
		Action: audit.BrowserRun, Target: "assistants/" + j.AssistantID.String(), Actor: j.AssistantID, Outcome: outcome,
		Details: map[string]string{
			"requestedBy": j.RequestedBy.String(), "channel": j.ChannelID.String(), "reply": j.ReplyID.String(), audit.Run: j.ReplyID.String(),
			"image": run.Digest, "hosts": strings.Join(browser.NavigatedHosts(run.Steps), ","), "steps": strconv.Itoa(len(run.Steps)), "ended": string(run.State),
			"cpu": strconv.Itoa(run.Resources.CPUMillis) + "m", "memory": strconv.Itoa(run.Resources.MemoryMiB) + "Mi",
			"timeout": run.Resources.Timeout.String(), "took": took.Round(time.Millisecond).String(), "screenshots": joinIDs(run.Outputs),
		},
	})
}

// browserGate keeps of g only what can decide a browser request: a rule
// whose tools leave use_browser out never applies, so such an allow
// denies everything and anything else of that kind goes; a rule whose
// targets can name nothing of the browser goes alike, or denies
// everything when it is an allow.
func browserGate(g runs.Gate) runs.Gate {
	var out runs.Gate
	for _, r := range g.Rules {
		switch {
		case r.Tool && (len(r.Targets) == 0 || slices.ContainsFunc(r.Targets, browserPattern)):
			out.Rules = append(out.Rules, r)
		case r.Action == "allow":
			return runs.Gate{DenyAll: true}
		}
	}
	return out
}

// browserPattern reports whether a hook's target pattern can match a
// browser target (browser, browser/<host>, browser/.<domain>).
func browserPattern(p string) bool {
	if prefix, wild := strings.CutSuffix(p, "*"); wild {
		return strings.HasPrefix("browser", prefix) || strings.HasPrefix(prefix, "browser")
	}
	return p == "browser" || strings.HasPrefix(p, "browser/")
}
