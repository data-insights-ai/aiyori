// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// releaseGate runs dev/release.sh notes v1.1.0 on main of a releaseRepo
// whose Makefile stands in for each step of the gate: it writes the
// target's name to the file CALLS, fails when FAILS holds a file of that
// name, and writes the coverage profile COVER names; with move-<target>
// in FAILS it commits, with dirty-<target> it leaves an untracked file,
// with image-<target> it makes that file FAILS/image, the ID docker then
// reports for aiyori-postgres:dev; it reads a line from the FIFO
// hold-<target> before it starts and writes one to the FIFO
// signal-<target> when it ends, and writes the name of a target that
// ended to CALLS.done.
// Go, Node, Docker and lsof are shims too (GO_VERSION, IMAGE_ID of
// aiyori-postgres:dev or none while FAILS/image does not exist, HELD a
// port that PID 4242 listens on);
// e2e's ports are 1 to 3, where nothing listens.
type releaseGate struct {
	*releaseRepo
	fails, calls string
	path         string
}

// alwaysRun are the gate's steps that run on every rerun of a commit.
var alwaysRun = []string{"changelog", "check-generated", "dev-up", "lint", "postgres-image"}

func newReleaseGate(t *testing.T) *releaseGate {
	t.Helper()
	r := newReleaseRepo(t)
	bin, dir := t.TempDir(), t.TempDir()
	for name, script := range map[string]string{
		"go":   "#!/bin/sh\ncase \"$1\" in env) echo \"${GO_VERSION:-go1.0}\" ;; tool) echo 'total: (statements) 50.0%' ;; esac\n",
		"node": "#!/bin/sh\necho v1.0.0\n",
		"docker": "#!/bin/sh\nif [ -e \"$FAILS/image\" ]; then cat \"$FAILS/image\"; exit; fi\n" +
			"case \"$IMAGE_ID\" in none) exit 1 ;; \"\") echo sha256:1 ;; *) echo \"$IMAGE_ID\" ;; esac\n",
		"lsof": "#!/bin/sh\ncase \"$* \" in *\"TCP:$HELD \"*) [ -n \"$HELD\" ] && echo 4242 ;; *) exit 1 ;; esac\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	g := &releaseGate{releaseRepo: r, fails: filepath.Join(dir, "fails"), calls: filepath.Join(dir, "calls"),
		path: "PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	if err := os.Mkdir(g.fails, 0o750); err != nil {
		t.Fatal(err)
	}
	r.write(r.work, ".gitignore", "build/\ndeploy/compose/.state/\n")
	r.write(r.work, "Makefile", "api-breaking:\n\t@true\n"+
		"check-generated lint test fuzz test-integration test-e2e test-services-down postgres-image dev-up changelog:\n"+
		"\t@if [ -e \"$$FAILS/hold-$@\" ]; then read -r _ <\"$$FAILS/hold-$@\"; fi\n"+
		"\t@echo $@ >>\"$$CALLS\"\n\t@if [ $@ = dev-up ]; then echo \"dev-up $(STATE)\" >>\"$$CALLS.state\"; fi\n"+
		"\t@test ! -e \"$$FAILS/$@\"\n\t@if [ -n \"$(COVER)\" ]; then echo 'mode: set' >\"$(COVER)\"; fi\n"+
		"\t@if [ -e \"$$FAILS/move-$@\" ]; then git commit -q --allow-empty -s -m 'fix: meanwhile'; fi\n"+
		"\t@if [ -e \"$$FAILS/dirty-$@\" ]; then touch stray; fi\n"+
		"\t@if [ -e \"$$FAILS/image-$@\" ]; then cp \"$$FAILS/image-$@\" \"$$FAILS/image\"; fi\n"+
		"\t@if [ -e \"$$FAILS/signal-$@\" ]; then echo >\"$$FAILS/signal-$@\"; fi\n\t@echo $@ >>\"$$CALLS.done\"\n")
	r.write(r.work, "deploy/upgrade.env", "FROM=v1.0.0\nSTOP=\n")
	r.write(r.work, "deploy/compose/compose", "#!/bin/sh\necho \"compose $AIYORI_STATE\" >>\"$CALLS.state\"\n")
	if err := os.Chmod(filepath.Join(r.work, "deploy/compose/compose"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.write(r.work, "deploy/compose/.state/load.json", "{}\n")
	r.run(r.work, "git", "add", ".")
	r.run(r.work, "git", "commit", "-q", "-s", "-m", "build: the gate's stand-ins")
	r.run(r.work, "git", "push", "-q", "origin", "main")
	return g
}

// notes runs the gate with the extra environment and returns the steps it
// ran, sorted.
func (g *releaseGate) notes(env ...string) (calls []string, out string, err error) {
	g.t.Helper()
	for _, file := range []string{g.calls, g.calls + ".done"} {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			g.t.Fatal(err)
		}
	}
	saved := g.env
	g.env = append(append(slices.Clone(saved), g.path, "CALLS="+g.calls, "FAILS="+g.fails,
		"E2E_PORT=1", "E2E_PWA_PORT=2", "E2E_POLICY_PORT=3"), env...)
	out, err = g.try(g.work, "bash", g.script, "notes", "v1.1.0")
	g.env = saved
	raw, readErr := os.ReadFile(g.calls)
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		g.t.Fatal(readErr)
	}
	calls = strings.Fields(string(raw))
	slices.Sort(calls)
	return calls, out, err
}

func (g *releaseGate) fail(step string, failing bool) {
	g.t.Helper()
	file := filepath.Join(g.fails, step)
	if !failing {
		if err := os.Remove(file); err != nil {
			g.t.Fatal(err)
		}
		return
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		g.t.Fatal(err)
	}
}

// gated is the commit the gate recorded for v1.1.0, or "".
func (g *releaseGate) gated() string {
	raw, err := os.ReadFile(filepath.Join(g.work, "build/release/gated-v1.1.0"))
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		g.t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

func sortedSteps(steps ...string) []string {
	steps = slices.Clone(steps)
	slices.Sort(steps)
	return steps
}

var allSteps = sortedSteps(append(slices.Clone(alwaysRun), "test", "fuzz", "test-integration", "test-e2e", "test-services-down")...)

// The seed stack is the one of STATE, which make release-notes hands on:
// its load-test seed is looked for there, and dev-up and the log of its
// migrations are of the same stack.
func TestTheGateMigratesTheSeedOfItsState(t *testing.T) {
	g := newReleaseGate(t)
	state := filepath.Join(t.TempDir(), "seed")
	if _, out, err := g.notes("STATE=" + state); err == nil || !strings.Contains(out, "no load-test seed in "+state) {
		t.Fatalf("without a seed there: %v:\n%s", err, out)
	}
	g.write(state, "load.json", "{}\n")
	if _, out, err := g.notes("STATE=" + state); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	raw, err := os.ReadFile(g.calls + ".state")
	if err != nil || string(raw) != "dev-up "+state+"\ncompose "+state+"\n" {
		t.Errorf("ran on %q, %v", raw, err)
	}
}

// make release-notes and make dev-up take STATE inside the checkout or
// outside it.
func TestMakeHandsTheStateOn(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for given, want := range map[string]string{
		"":              filepath.Join(root, "deploy/compose/.state"),
		"STATE=other":   filepath.Join(root, "other"),
		"STATE=/a/seed": "/a/seed",
	} {
		says := map[string]string{"release-notes": " STATE=" + want + " dev/release.sh notes"}
		for _, target := range []string{"dev-up", "dev-invite", "load", "dev-down", "demo-down"} {
			says[target] = "AIYORI_STATE=" + want + " "
		}
		for target, says := range says {
			args := slices.DeleteFunc([]string{"-n", target, "VERSION=v1.1.0", "EMAIL=a@example.org", given}, func(a string) bool { return a == "" })
			cmd := exec.CommandContext(t.Context(), "make", args...)
			cmd.Dir, cmd.Env = root, outsideMake()
			out, err := cmd.Output()
			if err != nil || !strings.Contains(string(out), says) {
				t.Errorf("make %s %s: %v, no %q in\n%s", target, given, err, says, out)
			}
		}
	}
}

// A rerun of the gate on the commit it passed reuses the passes of the
// unit, fuzz, integration and e2e suites, which depend on the commit and
// the toolchain alone, and says so; lint, the migrations against the
// seed stack and the changelog read state outside the commit and run
// again.
func TestTheGateReusesThePassesOfItsCommit(t *testing.T) {
	g := newReleaseGate(t)
	calls, out, err := g.notes()
	if err != nil || !slices.Equal(calls, allSteps) {
		t.Fatalf("first run: %v, ran %v:\n%s", err, calls, out)
	}
	head := g.run(g.work, "git", "rev-parse", "HEAD")
	if got := g.gated(); got != head {
		t.Fatalf("gated %q, want %s", got, head)
	}
	if err := os.Remove(filepath.Join(g.work, "build/release/gated-v1.1.0")); err != nil {
		t.Fatal(err)
	}
	calls, out, err = g.notes()
	if err != nil || !slices.Equal(calls, alwaysRun) {
		t.Fatalf("rerun: %v, ran %v, want %v:\n%s", err, calls, alwaysRun, out)
	}
	if !strings.Contains(out, "reused for "+head+": unit at ") || !strings.Contains(out, "e2e at ") {
		t.Errorf("the rerun does not name what it reused:\n%s", out)
	}
	if got := g.gated(); got != head {
		t.Errorf("gated %q after the rerun, want %s", got, head)
	}
}

// After a failure the gate records no gated commit, and its rerun on the
// same commit runs only the steps without a pass besides those that
// always run.
func TestTheGateRerunsOnlyWhatFailed(t *testing.T) {
	for failing, rerun := range map[string][]string{
		"test":             {"test", "fuzz", "test-integration", "test-e2e", "test-services-down"},
		"test-integration": {"test-integration", "test-services-down"},
		"test-e2e":         {"test-e2e"},
		"dev-up":           nil,
	} {
		t.Run(failing, func(t *testing.T) {
			g := newReleaseGate(t)
			g.fail(failing, true)
			calls, out, err := g.notes()
			if err == nil || g.gated() != "" || slices.Contains(calls, "changelog") {
				t.Fatalf("a failing %s: %v, gated %q, ran %v:\n%s", failing, err, g.gated(), calls, out)
			}
			g.fail(failing, false)
			calls, out, err = g.notes()
			if want := sortedSteps(append(slices.Clone(alwaysRun), rerun...)...); err != nil || !slices.Equal(calls, want) {
				t.Fatalf("rerun: %v, ran %v, want %v:\n%s", err, calls, want, out)
			}
			if g.gated() == "" {
				t.Error("no gated commit after every step passed")
			}
		})
	}
}

// Another commit, another Go and FRESH=1 run every step again; a dirty
// tree runs none.
func TestTheGateRunsEverythingForAnotherCommit(t *testing.T) {
	for name, c := range map[string]struct {
		change func(g *releaseGate)
		env    []string
	}{
		"a new commit": {change: func(g *releaseGate) {
			g.commit(g.work, "x", "4", "fix: another")
			g.run(g.work, "git", "push", "-q", "origin", "main")
		}},
		"another Go": {env: []string{"GO_VERSION=go2.0"}},
		"FRESH=1":    {env: []string{"FRESH=1"}},
	} {
		t.Run(name, func(t *testing.T) {
			g := newReleaseGate(t)
			calls, out, err := g.notes()
			if err != nil {
				t.Fatalf("first run: %v, ran %v:\n%s", err, calls, out)
			}
			if c.change != nil {
				c.change(g)
			}
			calls, out, err = g.notes(c.env...)
			if err != nil || !slices.Equal(calls, allSteps) || strings.Contains(out, "reused") {
				t.Errorf("rerun: %v, ran %v, want %v:\n%s", err, calls, allSteps, out)
			}
		})
	}
	g := newReleaseGate(t)
	g.write(g.work, "y", "untracked")
	calls, out, err := g.notes()
	if err == nil || len(calls) != 0 || !strings.Contains(out, "not clean") {
		t.Errorf("a dirty tree: %v, ran %v:\n%s", err, calls, out)
	}
}

// When a process holds a port the e2e suite serves the app on, the gate
// names it and does not start the suite, which Playwright would fail only
// with a generic error; integration runs regardless, so the rerun is e2e
// alone.
func TestTheGateNamesWhatHoldsAnE2EPort(t *testing.T) {
	g := newReleaseGate(t)
	calls, out, err := g.notes("HELD=2")
	if err == nil || g.gated() != "" || !strings.Contains(out, "e2e needs port 2, which PID 4242 holds") ||
		slices.Contains(calls, "test-e2e") || !slices.Contains(calls, "test-integration") {
		t.Fatalf("a held port: %v, gated %q, ran %v:\n%s", err, g.gated(), calls, out)
	}
	calls, out, err = g.notes()
	if want := sortedSteps(append(slices.Clone(alwaysRun), "test-e2e")...); err != nil || !slices.Equal(calls, want) {
		t.Errorf("rerun: %v, ran %v, want %v:\n%s", err, calls, want, out)
	}
}

// passes are the gate's recorded passes, one "step time key" per line.
func (g *releaseGate) passes() string {
	raw, err := os.ReadFile(filepath.Join(g.work, "build/release/passes"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		g.t.Fatal(err)
	}
	return string(raw)
}

// When HEAD moves or the working tree changes while the gate runs, the
// step that ends after it keeps no pass and no commit is gated, neither
// the old nor the new one.
func TestTheGateKeepsNothingWhenHeadMovesDuringIt(t *testing.T) {
	for change, step := range map[string]string{
		"move-fuzz":      "fuzz",
		"dirty-test-e2e": "e2e",
		"move-dev-up":    "",
	} {
		t.Run(change, func(t *testing.T) {
			g := newReleaseGate(t)
			g.fail(change, true)
			calls, out, err := g.notes()
			if err == nil || g.gated() != "" || !strings.Contains(out, "changed during the gate") {
				t.Fatalf("%s: %v, gated %q, ran %v:\n%s", change, err, g.gated(), calls, out)
			}
			if passes := g.passes(); step != "" && strings.Contains(passes, step+" ") {
				t.Errorf("%s kept a pass:\n%s", step, passes)
			}
		})
	}
}

// The integration tests' pass holds the ID of the aiyori-postgres:dev
// image they ran on: another image runs them again, and without the
// image no pass is kept.
func TestTheGateRerunsIntegrationOnAnotherImage(t *testing.T) {
	g := newReleaseGate(t)
	calls, out, err := g.notes()
	if err != nil {
		t.Fatalf("first run: %v, ran %v:\n%s", err, calls, out)
	}
	calls, out, err = g.notes("IMAGE_ID=sha256:2")
	if want := sortedSteps(append(slices.Clone(alwaysRun), "test-integration", "test-services-down")...); err != nil || !slices.Equal(calls, want) {
		t.Fatalf("another image: %v, ran %v, want %v:\n%s", err, calls, want, out)
	}
	calls, out, err = g.notes("IMAGE_ID=none")
	if err == nil || !slices.Contains(calls, "test-integration") || !strings.Contains(out, "no aiyori-postgres:dev image") {
		t.Errorf("no image: %v, ran %v:\n%s", err, calls, out)
	}
}

// The integration tests run on the aiyori-postgres image this commit
// builds, not on what aiyori-postgres:dev held before the gate (here the
// last release's, which the seed stack started from): dev-up builds this
// commit's again for the seed, and a pass keyed on the other image would
// be gone by the end of every run.
func TestTheGateRunsIntegrationOnTheImageOfItsCommit(t *testing.T) {
	g := newReleaseGate(t)
	g.write(g.fails, "image", "sha256:last-release\n")
	g.write(g.fails, "image-postgres-image", "sha256:this-commit\n")
	g.write(g.fails, "image-dev-up", "sha256:this-commit\n")
	calls, out, err := g.notes()
	if err != nil || !slices.Equal(calls, allSteps) {
		t.Fatalf("first run: %v, ran %v:\n%s", err, calls, out)
	}
	passes := g.passes()
	if !strings.Contains(passes, ":sha256:this-commit\n") || strings.Contains(passes, "last-release") {
		t.Errorf("integration's pass is not keyed on this commit's image:\n%s", passes)
	}
	if err := os.Remove(filepath.Join(g.work, "build/release/gated-v1.1.0")); err != nil {
		t.Fatal(err)
	}
	g.write(g.fails, "image", "sha256:last-release\n")
	calls, out, err = g.notes()
	if err != nil || !slices.Equal(calls, alwaysRun) {
		t.Errorf("rerun: %v, ran %v, want %v:\n%s", err, calls, alwaysRun, out)
	}
}

// When dev-up's build of the postgres image gets another ID than the
// gate's own (a build that is not reproducible, or another worktree's
// meanwhile), integration's pass is gone and nothing is gated; the gate
// says that the image changed rather than only that the pass is missing.
func TestTheGateNamesAPostgresImageThatChangedUnderIt(t *testing.T) {
	g := newReleaseGate(t)
	g.write(g.fails, "image-postgres-image", "sha256:first-build\n")
	g.write(g.fails, "image-dev-up", "sha256:second-build\n")
	calls, out, err := g.notes()
	if err == nil || g.gated() != "" || slices.Contains(calls, "changelog") ||
		!strings.Contains(out, "integration passed on aiyori-postgres:dev sha256:first-build, which is sha256:second-build now") {
		t.Errorf("a rebuilt image: %v, gated %q, ran %v:\n%s", err, g.gated(), calls, out)
	}
}

// A pass whose coverage profile is gone counts for nothing: the coverage
// report needs it, so the suite runs again.
func TestTheGateRerunsASuiteWhoseCoverageIsGone(t *testing.T) {
	g := newReleaseGate(t)
	calls, out, err := g.notes()
	if err != nil {
		t.Fatalf("first run: %v, ran %v:\n%s", err, calls, out)
	}
	if err := os.Remove(filepath.Join(g.work, "build/release/coverage-unit.out")); err != nil {
		t.Fatal(err)
	}
	calls, out, err = g.notes()
	if want := sortedSteps(append(slices.Clone(alwaysRun), "test")...); err != nil || !slices.Equal(calls, want) {
		t.Errorf("rerun: %v, ran %v, want %v:\n%s", err, calls, want, out)
	}
}

// When the integration tests' pass cannot be kept (here: no image), the
// gate still waits for the e2e suite to end, which would otherwise keep
// its ports and fail the rerun the same way. The e2e stand-in starts only
// after the integration stand-in ended.
func TestTheGateWaitsForE2EWhenIntegrationsPassFails(t *testing.T) {
	g := newReleaseGate(t)
	hold, signal := filepath.Join(g.fails, "hold-test-e2e"), filepath.Join(g.fails, "signal-test-integration")
	g.run(g.fails, "mkfifo", hold, signal)
	holding, ending := openFIFO(t, hold), openFIFO(t, signal)
	ended := make(chan gateEnd, 1)
	go func() {
		_, out, err := g.notes("IMAGE_ID=none")
		ended <- gateEnd{out, err}
	}()
	deadline := time.After(time.Minute)
	integrated := make(chan error, 1)
	go func() {
		_, err := ending.Read(make([]byte, 1))
		integrated <- err
	}()
	select {
	case err := <-integrated:
		if err != nil {
			t.Fatal(err)
		}
	case got := <-ended:
		t.Fatalf("the gate ended before integration did: %v\n%s", got.err, got.out)
	case <-deadline:
		t.Fatal("integration did not end within a minute")
	}
	// The line waits in the FIFO while this end is open, so it reaches the
	// e2e stand-in whether or not it has opened its hold yet.
	if _, err := holding.WriteString("go\n"); err != nil {
		t.Fatal(err)
	}
	var got gateEnd
	select {
	case got = <-ended:
	case <-deadline:
		t.Fatal("the gate did not end within a minute")
	}
	if got.err == nil || !strings.Contains(got.out, "no aiyori-postgres:dev image") {
		t.Fatalf("want refused for the missing image, got %v:\n%s", got.err, got.out)
	}
	raw, err := os.ReadFile(g.calls + ".done")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Fields(string(raw)), "test-e2e") {
		t.Errorf("the gate ended before e2e did; ended: %s", raw)
	}
}

// gateEnd is what a run of the gate in its own goroutine returned.
type gateEnd struct {
	out string
	err error
}

// openFIFO opens a FIFO for reading and writing before the gate starts,
// and closes it when the test ends. Such an open does not wait for the
// other end, and with this end open the stand-ins' opens do not wait
// either, so the FIFO carries lines, not the timing of opens and closes.
// A rendezvous of opens could hang: on macOS a reader asleep in open can
// miss a writer that opens and closes at once, and an open whose other
// end never comes (a gate that ended early) waits forever.
func openFIFO(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// A port that takes connections while lsof names no process (another
// user's, or lsof missing) still stops e2e; Vite listens on ::1 alone.
// Without timeout (exit 127) the gate probes the port without a time
// limit and says so, rather than counting it as free.
func TestTheGateFindsAnE2EPortLsofCannotName(t *testing.T) {
	for name, noTimeout := range map[string]bool{"with timeout": false, "timeout missing": true} {
		t.Run(name, func(t *testing.T) {
			port := listenOnLocalhost(t)
			g := newReleaseGate(t)
			env := []string{"E2E_PWA_PORT=" + port}
			if noTimeout {
				env = append(env, g.pathWithout(t, "timeout"))
			}
			calls, out, err := g.notes(env...)
			if err == nil || !strings.Contains(out, "e2e needs port "+port+", which a process lsof cannot name holds") || slices.Contains(calls, "test-e2e") {
				t.Errorf("a port lsof cannot name: %v, ran %v:\n%s", err, calls, out)
			}
			if said := strings.Contains(out, "timeout is missing, so port "+port+" is probed without a time limit"); said != noTimeout {
				t.Errorf("the gate says timeout is missing: %t, want %t:\n%s", said, noTimeout, out)
			}
		})
	}
}

// listenOnLocalhost listens where Vite does, on ::1 or else on localhost,
// until the test ends, and returns the port.
func listenOnLocalhost(t *testing.T) string {
	t.Helper()
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp6", "[::1]:0")
	if err != nil {
		listener, err = config.Listen(t.Context(), "tcp", "localhost:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
}

// pathWithout is the gate's PATH with a shim in front that makes tool
// exit 127, as a shell does for a command it cannot find.
func (g *releaseGate) pathWithout(t *testing.T, tool string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\nexit 127\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return "PATH=" + bin + string(os.PathListSeparator) + strings.TrimPrefix(g.path, "PATH=")
}
