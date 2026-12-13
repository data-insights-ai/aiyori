// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"archive/tar"
	"bytes"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	idaccounts "github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// commanding is a filing whose commands run in fake offline sandboxes.
type commanding struct {
	*filing
	runs   *assistanttest.Sandboxes
	box    *assistanttest.Sandbox
	runner *sandbox.ScriptRunner
}

func newCommanding(t *testing.T, servers map[string]int) *commanding {
	t.Helper()
	f := newFiling(t)
	c := &commanding{filing: f, runs: assistanttest.NewSandboxes(f.rules), box: &assistanttest.Sandbox{}}
	f.scripts = c.runs
	f.sandbox = sandbox.SandboxLimits{
		Servers: servers, Capacity: runs.Resources{CPUMillis: 2000, MemoryMiB: 4096}, PerPerson: 5, PerChannel: 5, PerTemplate: 5, MaxWait: time.Hour,
	}
	f.command = runs.Resources{CPUMillis: 1000, MemoryMiB: 1024, Timeout: 5 * time.Minute}
	f.serve()
	c.runner = sandbox.NewScriptRunner(sandbox.ScriptRunnerPorts{
		Runs: c.runs, Sandbox: c.box, Chat: f.chats, Audit: f.audit, Workspaces: f.client, MaxWorkspace: 1 << 20, Now: func() time.Time { return f.now },
	}, f.sandbox)
	return c
}

// archive is a tar archive as the sandbox's wrapper leaves it: the
// folder first, then each entry.
func archive(t *testing.T, entries ...*tar.Header) []byte {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, h := range append([]*tar.Header{{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755}}, entries...) {
		body := h.Linkname
		if h.Typeflag == tar.TypeReg {
			h.Size, h.Linkname = int64(len(body)), ""
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = w.Write([]byte(body))
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// file is a plain file of an archive; its text rides in Linkname until
// archive writes it.
func file(name, text string) *tar.Header {
	return &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Linkname: text}
}

// A command runs offline in a new sandbox over a copy of the workspace;
// the answer waits for it like a script. What it leaves becomes the
// workspace: a new file is kept, a removed one goes, and a link or a path
// out of the workspace is left out. The model reads the exit code, the
// output and what changed; the audit names the command's digest, never
// its text.
func TestACommandRunsOverTheWorkspaceAndKeepsWhatItLeft(t *testing.T) {
	c := newCommanding(t, map[string]int{"offline": 1})
	c.writer.Rounds = []assistanttest.Round{
		{Calls: []runs.ToolCall{
			call("w1", "write_file", map[string]any{"path": "data.csv", "content": "b\na\n"}),
			call("w2", "write_file", map[string]any{"path": "old.txt", "content": "gone soon"}),
		}},
		{Calls: []runs.ToolCall{call("r", "run", map[string]any{"command": "sort data.csv > sorted.csv && rm old.txt"})}},
		{Pieces: []string{"Sorted."}},
	}
	j := c.askIn(c.general, "sort the data")
	first := c.firstCall(j)
	if !offers(first, "run") || strings.Contains(string(mustJSON(t, first.Tools)), `"internet"`) {
		t.Fatalf("run is not offered, or with internet without the web switch: %+v", first.Tools)
	}
	if got := c.reply(j).Answer; got.State != chat.AnswerWaiting || got.WaitingFor != chat.WaitingSandbox {
		t.Fatalf("answer %+v", got)
	}
	c.box.Result = sandbox.SandboxResult{ExitCode: 0, Output: "done", Files: []runs.SandboxFile{{Path: "/tmp/aiyori-workspace.tar", Content: archive(t,
		file("./data.csv", "b\na\n"), file("./sorted.csv", "a\nb\n"), file("../escape.txt", "x"),
		&tar.Header{Name: "./passwd", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	)}}}
	for _, id := range c.runs.Started() {
		if err := c.runner.Run(t.Context(), id, false); err != nil {
			t.Fatal(err)
		}
	}
	spec := c.box.Specs()[0]
	if spec.Network != "offline" || spec.Dir != "/tmp" || spec.Command[0] != "sh" || spec.Command[4] != "sort data.csv > sorted.csv && rm old.txt" ||
		!slices.ContainsFunc(spec.Files, func(f runs.SandboxFile) bool { return f.Path == "data.csv" && string(f.Content) == "b\na\n" }) ||
		!slices.Equal(spec.Collect, []string{"/tmp/aiyori-workspace.tar"}) || spec.Resources.Timeout != 5*time.Minute {
		t.Fatalf("spec %+v", spec)
	}
	for _, resume := range c.rules.Resumed() {
		c.answer(resume)
	}
	if text, ok := c.stored(j, "sorted.csv"); !ok || text != "a\nb\n" {
		t.Errorf("sorted.csv is %q (%v)", text, ok)
	}
	for _, gone := range []string{"old.txt", "escape.txt", "passwd"} {
		if _, ok := c.stored(j, gone); ok {
			t.Errorf("%s is in the workspace", gone)
		}
	}
	r := c.writer.Calls()[2].Turns[1].Results[0]
	if r.IsError || !strings.Contains(r.Content, `"exitCode":0`) || !strings.Contains(r.Content, "1 files written (sorted.csv), 1 removed") ||
		!strings.Contains(r.Content, "2 links or special files were left out") {
		t.Errorf("the model read %+v", r)
	}
	e, ok := lastEntry(c.audit.Entries(), audit.CommandRun)
	if !ok || e.Details["network"] != "offline" || e.Details["ended"] != "done" || !strings.HasPrefix(e.Details["digest"], "sha256:") ||
		strings.Contains(e.Details["digest"], "sort") {
		t.Errorf("audit %+v", e)
	}
}

// internet is offered only with the web switch where an internet server
// runs, and a command with it always asks the person first, even as the
// run's first call: the workspace and the conversation's files it gets
// may hold what someone else wrote, which it could carry out. No rule
// lifts that; after the yes it runs on an internet server.
func TestACommandReachesTheInternetOnlyWithTheWebSwitchAndAYes(t *testing.T) {
	c := newCommanding(t, map[string]int{"offline": 1, "internet": 1})
	on := true
	if _, err := c.service.Update(c.admin, c.helper.ID, assistant.Change{Web: &on}); err != nil {
		t.Fatal(err)
	}
	c.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionAllow, "run")
	c.writer.Rounds = []assistanttest.Round{
		{Calls: []runs.ToolCall{call("r", "run", map[string]any{"command": "pip download requests", "internet": true})}},
	}
	j := c.askIn(c.general, "fetch the package")
	first := c.firstCall(j)
	if !strings.Contains(string(mustJSON(t, first.Tools)), `"internet"`) {
		t.Fatal("internet is not offered with the web switch")
	}
	if got := c.reply(j).Answer; got.State != chat.AnswerWaiting || got.WaitingFor == chat.WaitingSandbox {
		t.Fatalf("answer %+v, want it waiting for ada", got)
	}
	if len(c.runs.Started()) != 0 {
		t.Error("the command ran before the person said yes")
	}
	c.decide(j, true)
	started := c.runs.Started()
	if len(started) != 1 {
		t.Fatalf("%d runs after the yes", len(started))
	}
	if run, err := c.runs.Run(t.Context(), started[0]); err != nil || run.Network != "internet" {
		t.Errorf("run %+v %v", run, err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// decide answers the one call j waits on as ada, and answers on.
func (c *commanding) decide(j chat.AnswerJob, confirm bool) {
	c.t.Helper()
	rules := c.decider()
	pending, err := rules.Confirmations(c.ada)
	if err != nil || len(pending) != 1 || pending[0].Call.Name != "run" || pending[0].Call.Input["internet"] != true {
		c.t.Fatalf("pending %+v: %v", pending, err)
	}
	if _, err := rules.Decide(c.ada, pending[0].ID, pending[0].Call.Hash(), confirm, false, nil); err != nil {
		c.t.Fatal(err)
	}
	for _, resume := range c.rules.Resumed() {
		c.answer(resume)
	}
}

// A command runs under its answer's grant but past its time, as the
// answer waited for it: while it runs it reads and keeps the workspace;
// a revoked key or a disabled person closes it, and a held answer keeps
// nothing it changed.
func TestARunningCommandFollowsItsAnswersGrant(t *testing.T) {
	c := newCommanding(t, map[string]int{"offline": 1})
	c.writer.Rounds = []assistanttest.Round{
		{Calls: []runs.ToolCall{call("w", "write_file", map[string]any{"path": "data.csv", "content": "b\na\n"})}},
		{Calls: []runs.ToolCall{call("r", "run", map[string]any{"command": "sort data.csv"})}},
	}
	j := c.askIn(c.general, "sort it")
	c.answer(j)
	started := c.runs.Started()
	if len(started) != 1 {
		t.Fatalf("%d runs", len(started))
	}
	run := started[0]
	sorted := []workfiles.Content{{Path: "sorted.csv", Content: []byte("a\nb\n")}}

	c.grants.lasting = -time.Minute
	if files, err := c.client.Contents(t.Context(), run); err != nil || len(files) != 1 || files[0].Path != "data.csv" {
		t.Fatalf("a running command past its grant's time reads %+v: %v", files, err)
	}
	if err := c.client.Apply(t.Context(), run, sorted, nil); err != nil {
		t.Fatalf("a running command past its grant's time keeps nothing: %v", err)
	}
	c.grants.key = uuid.NewV7()
	if _, err := c.client.Contents(t.Context(), run); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a revoked key: %v", err)
	}
	c.grants.key = uuid.UUID{}

	if err := c.chats.HoldAnswer(c.ada, j.ReplyID, c.adaID); err != nil {
		t.Fatal(err)
	}
	if err := c.client.Apply(t.Context(), run, sorted, []string{"data.csv"}); !errors.Is(err, workfiles.ErrHeld) {
		t.Errorf("a held answer kept a change: %v", err)
	}
	if _, err := idaccounts.New(c.identities.Core(), c.accounts).DisableUser(c.admin, c.adaID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.client.Contents(t.Context(), run); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a disabled person: %v", err)
	}
}
