// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The smoke test calls PUBLIC_URL and checks its certificate: against
// Caddy's local CA while PUBLIC_TLS is empty or internal, against the
// system's CAs for a public certificate, and never without a check.
func TestDeploySmokeChecksTheCertificate(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ env, url, ca string }{
		"no settings":         {"", "https://localhost:8443/", "ca: CADDY-CA"},
		"an empty PUBLIC_TLS": {"PUBLIC_HOST=chat.example.org\nPUBLIC_TLS=\n", "https://chat.example.org:8443/", "ca: CADDY-CA"},
		"internal":            {"PUBLIC_HOST=chat.example.org\nPUBLIC_TLS=internal\nPUBLIC_PORT=9443\n", "https://chat.example.org:9443/", "ca: CADDY-CA"},
		"ACME":                {"PUBLIC_HOST=chat.example.org\nPUBLIC_TLS=ops@example.org\nPUBLIC_PORT=443\n", "https://chat.example.org:443/", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := smokeCalls(t, c.env)
			for _, path := range []string{"api/v1/health", "", "docs/", "docs/THIRD_PARTY_LICENSES"} {
				if !strings.Contains(got, c.url+path+"\n") {
					t.Errorf("no call of %s:\n%s", c.url+path, got)
				}
			}
			want := 0
			if c.ca != "" {
				want = 5
			}
			if strings.Count(got, "--cacert") != want || !strings.Contains(got, c.ca) {
				t.Errorf("want %d calls trusting %q:\n%s", want, c.ca, got)
			}
			if slices.ContainsFunc(slices.Collect(strings.FieldsSeq(got)), func(f string) bool { return f == "-k" || f == "--insecure" }) {
				t.Errorf("a call skips the certificate check:\n%s", got)
			}
		})
	}
}

// smokeHost is a host's deploy/compose with the scripts deploy.sh smoke
// runs, and the upgrade rules it reads.
func smokeHost(t *testing.T) string {
	t.Helper()
	host := filepath.Join(t.TempDir(), "deploy", "compose")
	for _, file := range []string{"deploy.sh", "compose.sh", "../upgrade.sh"} {
		script, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		writeScript(t, filepath.Join(host, file), string(script))
	}
	return host
}

// smokeCalls runs deploy.sh smoke on a host whose .env is env and returns
// what curl was called with, one call a line, each --cacert's file after
// it.
func smokeCalls(t *testing.T, env string) string {
	t.Helper()
	host := smokeHost(t)
	writeFile(t, filepath.Join(host, ".env"), env)
	log := filepath.Join(t.TempDir(), "curl.log")
	cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "smoke")
	cmd.Env = append(hostEnv(releaseShims(t, "", nil)), "CURL_LOG="+log)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("smoke: %v\n%s", err, out)
	}
	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return string(calls)
}

// The smoke test fails when a target Prometheus scrapes is down, such as
// an exporter that restarts in a loop, and names it; it asks only once
// every target has been scraped after it began.
func TestDeploySmokeFailsWhenATargetIsDown(t *testing.T) {
	t.Parallel()
	host := smokeHost(t)
	log := filepath.Join(t.TempDir(), "docker.log")
	cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "smoke")
	cmd.Env = append(hostEnv(releaseShims(t, "", nil)), "TARGET_DOWN=redis-exporter", "DOCKER_LOG="+log)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), `up{job="redis-exporter"} => 0`) {
		t.Errorf("smoke: %v\n%s; want a failure naming redis-exporter", err, out)
	}
	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	scraped := strings.Index(string(calls), `count(up{job!="audit-verify"}) == count(timestamp(up{job!="audit-verify"}) > `)
	if scraped < 0 || scraped > strings.Index(string(calls), `up{job!="audit-verify"} == 0`) {
		t.Errorf("smoke asked for the down targets before every target was scraped:\n%s", calls)
	}
}

// A dead Alertmanager sends no alert, its own included, so the smoke test
// names it and fails; within a release, which holds the host's lock, it
// only names it, as a wrong mail setting is no reason to roll back.
func TestDeploySmokeNamesADeadAlertmanager(t *testing.T) {
	t.Parallel()
	for name, locked := range map[string]string{"by hand": "", "in a release": "1"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host := smokeHost(t)
			cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "smoke")
			cmd.Env = append(hostEnv(releaseShims(t, "", nil)), "TARGET_DOWN=alertmanager", "AIYORI_LOCKED="+locked)
			out, err := cmd.CombinedOutput()
			if (err == nil) != (locked != "") || !strings.Contains(string(out), "NO ALERT IS SENT") {
				t.Errorf("smoke: %v\n%s", err, out)
			}
		})
	}
}

// Right after web starts, a host behind Traefik presents Traefik's
// default certificate until Traefik routes to web, and a new host none
// until its first certificate is issued: the smoke test waits up to
// SMOKE_TLS_WAIT seconds for a trusted certificate, and fails at once on
// anything else.
func TestDeploySmokeWaitsForATrustedCertificate(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		tlsFails, code, wait string
		noCSP                bool
		ok                   bool
		sleeps, output       string
	}{
		"untrusted once":            {tlsFails: "1", ok: true, sleeps: "2\n", output: "monitoring: every Prometheus target is up"},
		"untrusted for the wait":    {tlsFails: "always", wait: "6", sleeps: "2\n2\n2\n", output: "presents no trusted certificate after 6s"},
		"no handshake once":         {tlsFails: "1", code: "35", ok: true, sleeps: "2\n", output: "monitoring: every Prometheus target is up"},
		"no handshake for the wait": {tlsFails: "always", code: "35", wait: "4", sleeps: "2\n2\n", output: "presents no trusted certificate after 4s"},
		"no CSP":                    {noCSP: true, output: "not served with its Content-Security-Policy"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host := smokeHost(t)
			writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\nPUBLIC_TLS=ops@example.org\nPUBLIC_PORT=443\n")
			dir := t.TempDir()
			sleeps := filepath.Join(dir, "sleep.log")
			bin := releaseShims(t, "", nil)
			clockOfSleeps(t, bin)
			env := append(hostEnv(bin), "SLEEP_LOG="+sleeps)
			if c.tlsFails != "" {
				fails := filepath.Join(dir, "tls-fails")
				writeFile(t, fails, c.tlsFails)
				env = append(env, "TLS_FAILS="+fails)
			}
			if c.code != "" {
				env = append(env, "TLS_CODE="+c.code)
			}
			if c.wait != "" {
				env = append(env, "SMOKE_TLS_WAIT="+c.wait)
			}
			if c.noCSP {
				env = append(env, "NO_CSP=1")
			}
			cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "smoke")
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			if (err == nil) != c.ok || !strings.Contains(string(out), c.output) {
				t.Errorf("smoke: %v\n%s; want success %v with %q", err, out, c.ok, c.output)
			}
			got, _ := os.ReadFile(sleeps)
			if string(got) != c.sleeps {
				t.Errorf("waited %q, want %q", got, c.sleeps)
			}
		})
	}
}

// A wait ends by the clock too: a connection that stalls for longer than
// the wait is not tried again, whatever the count of pauses.
func TestDeploySmokeWaitEndsByTheClock(t *testing.T) {
	t.Parallel()
	host := smokeHost(t)
	bin := releaseShims(t, "", nil)
	clockOfSleeps(t, bin)
	writeScript(t, filepath.Join(bin, "curl"), "sleep 7\nexit 35\n")
	sleeps := filepath.Join(t.TempDir(), "sleep.log")
	cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "smoke")
	cmd.Env = append(hostEnv(bin), "SMOKE_TLS_WAIT=10", "SLEEP_LOG="+sleeps)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "presents no trusted certificate after 10s") {
		t.Errorf("smoke: %v\n%s", err, out)
	}
	assertFile(t, sleeps, "7\n2\n7\n")
}

// clockOfSleeps gives the tools in bin a clock, for date +%s, that only
// their sleep moves, so a wait ends the same on a busy machine.
func clockOfSleeps(t *testing.T, bin string) {
	t.Helper()
	writeFile(t, filepath.Join(bin, "clock"), "1800000000\n")
	writeScript(t, filepath.Join(bin, "sleep"), readFile(t, filepath.Join(bin, "sleep"))+
		`read -r now <"${0%/*}/clock"; echo $((now + $1)) >"${0%/*}/clock"`+"\n")
	writeScript(t, filepath.Join(bin, "date"), `[ "$*" != +%s ] || exec cat "${0%/*}/clock"; exec /bin/date "$@"`+"\n")
}

// Only the certificate check is waited for: another failure of the
// first call, such as an api that answers with an error, fails at once.
func TestDeploySmokeFailsAtOnceWhenTheAPIFails(t *testing.T) {
	t.Parallel()
	host := smokeHost(t)
	dir := t.TempDir()
	fails := filepath.Join(dir, "fails")
	writeFile(t, fails, "")
	sleeps := filepath.Join(dir, "sleep.log")
	cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "smoke")
	cmd.Env = append(hostEnv(releaseShims(t, "", nil)), "SMOKE_FAILS="+fails, "SLEEP_LOG="+sleeps)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Errorf("smoke passed after a failed call:\n%s", out)
	}
	if got, err := os.ReadFile(sleeps); err == nil {
		t.Errorf("smoke waited %q after a failure that is not the certificate's", got)
	}
}

// A wait that is not whole seconds up to a day is refused before any
// check: it could otherwise pass for an endless wait or none, and bash
// would read a leading zero as octal.
func TestDeploySmokeRefusesAWaitThatIsNoNumber(t *testing.T) {
	t.Parallel()
	for _, setting := range []string{"SMOKE_TLS_WAIT=1m", "SMOKE_SCRAPE_WAIT=-5",
		"SMOKE_TLS_WAIT=08", "SMOKE_TLS_WAIT=99999", "SMOKE_TLS_WAIT=123456789012345678901"} {
		t.Run(setting, func(t *testing.T) {
			t.Parallel()
			host := smokeHost(t)
			log := filepath.Join(t.TempDir(), "curl.log")
			cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "smoke")
			cmd.Env = append(hostEnv(releaseShims(t, "", nil)), setting, "CURL_LOG="+log)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "must be whole seconds from 0 to 86400") {
				t.Errorf("smoke with %s: %v\n%s; want a refusal", setting, err, out)
			}
			calls, err := os.ReadFile(log)
			if err == nil {
				t.Errorf("smoke with %s called curl first:\n%s", setting, calls)
			}
		})
	}
}
