// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package sandbox

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// page serves a page that shows the cookie it got, sets one at /set,
// redirects to 127.0.0.2 at /away and has a form at /form.
const page = `require("http").createServer((q, r) => {
  const u = new URL(q.url, "http://page");
  r.setHeader("Content-Type", "text/html");
  if (u.pathname === "/set") r.setHeader("Set-Cookie", "run=one; Max-Age=3600");
  if (u.pathname === "/away") { r.writeHead(302, { Location: "http://127.0.0.2:8099/" }); r.end(); return; }
  if (u.pathname === "/form") { r.end('<form action="/echo"><input id="q" name="q" aria-label="Search"><button id="go">Go</button></form>'); return; }
  if (u.pathname === "/echo") { r.end("<h1>echo:" + u.searchParams.get("q") + "</h1>"); return; }
  r.end("<h1>cookie:" + (q.headers.cookie || "none") + "</h1>");
}).listen(8099, "0.0.0.0");`

// deny keeps the browser from 127.0.0.2 by a rule; the call named
// 127.0.0.1 and the person confirmed it, so only the rule decides.
const deny = `{"denyAll":false,"rules":[{"action":"deny","tool":true,"targets":["browser/127.0.0.2"]}],"hosts":["127.0.0.1"],"confirmed":true}`

// The driver in the pinned browser image, as nobody, opens a page, reads
// it, types into a form and clicks, and takes a screenshot; a second run
// in the same container gets no cookie of the first, since each run's
// profile is in memory. The sandbox around it is opensandbox's and the
// compose tests'.
func TestTheBrowserDriverReadsPagesAndKeepsNoCookies(t *testing.T) {
	dir, results := drive(t, []run{
		{"one", `[{"action":"navigate","url":"http://127.0.0.1:8099/set"},{"action":"navigate","url":"http://127.0.0.1:8099/"},` +
			`{"action":"snapshot"},{"action":"screenshot"}]`, deny},
		{"two", `[{"action":"navigate","url":"http://127.0.0.1:8099/"},{"action":"snapshot"}]`, deny},
		// Click and type reach Playwright MCP by its parameters.
		{"form", `[{"action":"navigate","url":"http://127.0.0.1:8099/form"},{"action":"type","target":"#q","element":"Search","text":"hello"},` +
			`{"action":"click","target":"#go","element":"Go"},{"action":"snapshot"}]`, deny},
	})
	one := results["one"]
	if len(one) != 4 || !strings.Contains(one[2].Text, "cookie:run=one") || one[3].Screenshot != "shot-1.jpeg" ||
		strings.Contains(one[0].Text, "Ran Playwright code") {
		t.Fatalf("first run: %+v", one)
	}
	if shot, err := os.ReadFile(filepath.Join(dir, "one", "shot-1.jpeg")); err != nil || !bytes.HasPrefix(shot, jpegMagic) {
		t.Fatalf("screenshot: %v, %d bytes", err, len(shot))
	}
	if two := results["two"]; len(two) != 2 || !strings.Contains(two[1].Text, "cookie:none") {
		t.Errorf("second run saw the first one's cookie: %+v", two)
	}
	if form := results["form"]; len(form) != 4 || !form[1].OK || !form[2].OK || !strings.Contains(form[3].Text, "echo:hello") {
		t.Errorf("type and click: %+v", form)
	}
}

// A rule keeps the browser from a host however it is spelled (hex, IPv4
// mapped in IPv6) and however the browser gets there (a redirect), and a
// rule on browser/.<domain> from every name under it; without the
// person's yes a redirect reaches no host the steps do not navigate to,
// and with it and without a rule the same redirect gets to the page. The gate answers 403, which the
// browser reports.
func TestTheBrowserDriverKeepsToTheRules(t *testing.T) {
	_, results := drive(t, []run{
		{"redirect", `[{"action":"navigate","url":"http://127.0.0.1:8099/away"},{"action":"snapshot"}]`, deny},
		{"hex", `[{"action":"navigate","url":"http://0x7f.0.0.2:8099/"}]`, deny},
		{"mapped", `[{"action":"navigate","url":"http://[::ffff:127.0.0.2]:8099/"}]`, deny},
		{"subdomain", `[{"action":"navigate","url":"http://a.b.evil.example:8099/"}]`,
			`{"rules":[{"action":"deny","tool":true,"targets":["browser/.evil.example"]}],"hosts":[],"confirmed":true}`},
		{"denyAll", `[{"action":"navigate","url":"http://127.0.0.1:8099/"}]`, `{"denyAll":true,"rules":[],"hosts":["127.0.0.1"]}`},
		{"unconfirmed", `[{"action":"navigate","url":"http://127.0.0.1:8099/away"},{"action":"snapshot"}]`, `{"rules":[],"hosts":["127.0.0.1"]}`},
		{"allowed", `[{"action":"navigate","url":"http://127.0.0.1:8099/away"},{"action":"snapshot"}]`, `{"rules":[],"hosts":["127.0.0.1"],"confirmed":true}`},
	})
	for _, name := range []string{"redirect", "hex", "mapped", "subdomain", "denyAll", "unconfirmed"} {
		if steps := results[name]; len(steps) != 1 || steps[0].OK || !strings.Contains(steps[0].Text, "ERR_HTTP_RESPONSE_CODE_FAILURE") {
			t.Errorf("%s reached a denied host: %+v", name, steps)
		}
	}
	if allowed := results["allowed"]; len(allowed) != 2 || !strings.Contains(allowed[1].Text, "cookie:none") {
		t.Errorf("the redirect without a rule: %+v", allowed)
	}
}

// run is one run of the driver: its steps and its gate.
type run struct{ name, steps, gate string }

// drive runs the driver once per run, in order, in one container of the
// browser image beside the page, and returns the folder with each run's
// files and what each step of each run returned.
func drive(t *testing.T, plan []run) (string, map[string][]runs.BrowserDone) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("browse.mjs", string(BrowseDriver))
	write("page.js", page)
	names := make([]string, len(plan))
	for i, r := range plan {
		write(r.name+".json", r.steps)
		write(r.name+".gate.json", r.gate)
		names[i] = r.name
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	script := `node /w/page.js & mkdir -p /tmp/run && cd /tmp/run && cp /w/browse.mjs . &&
for n in ` + strings.Join(names, " ") + `; do cp /w/$n.json steps.json && cp /w/$n.gate.json gate.json && node browse.mjs &&
mkdir /w/$n && cp /tmp/browser/result/* /w/$n/ && rm -r /tmp/browser; done`
	out, err := exec.CommandContext(t.Context(), "docker", "run", "--rm", "--user", "65534:65534", "-v", dir+":/w",
		"--entrypoint", "sh", browserImage(t), "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("docker run: %v\n%s", err, out)
	}
	results := map[string][]runs.BrowserDone{}
	for _, name := range names {
		var result struct {
			Steps []runs.BrowserDone `json:"steps"`
		}
		raw, err := os.ReadFile(filepath.Join(dir, name, "result.json"))
		if err != nil || json.Unmarshal(raw, &result) != nil {
			t.Fatalf("%s: %v", name, err)
		}
		results[name] = result.Steps
	}
	return dir, results
}

// browserImage is the default browser image of internal/modules/assistant/wire/sandbox.go.
func browserImage(t *testing.T) string {
	t.Helper()
	source, err := os.ReadFile("../../wire/sandbox.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`defaultBrowserImage = "([^"]+)"`).FindSubmatch(source)
	if m == nil {
		t.Fatal("internal/modules/assistant/wire/sandbox.go names no default browser image")
	}
	return string(m[1])
}
