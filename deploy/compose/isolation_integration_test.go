// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package compose_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// docker runs the Docker CLI and returns its output.
func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// cleanup runs docker after the test, whatever became of its context.
func cleanup(t *testing.T, args ...string) {
	t.Cleanup(func() { _ = exec.CommandContext(context.WithoutCancel(t.Context()), "docker", args...).Run() })
}

// isolation is a copy of Aiyori's networks as compose.yaml declares
// them (internal, driver options), under names of its own.
type isolation struct {
	t       *testing.T
	prefix  string
	image   string // busybox nc, nslookup and wget, already on a host that runs Aiyori
	runtime string // runsc, as sandboxes run, where Docker has it
	bin     string // Aiyori's binary, once built
}

func newIsolation(t *testing.T) *isolation {
	t.Helper()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	s := &isolation{t: t, prefix: "isolation-" + hex.EncodeToString(b) + "-", image: load(t).Services["redis"].Image, runtime: "runc"}
	if strings.Contains(docker(t, "info", "--format", "{{json .Runtimes}}"), `"runsc"`) {
		s.runtime = "runsc"
	}
	f := loadSandbox(t)
	for n := range load(t).Networks {
		if n == "public" {
			continue
		}
		args := []string{"network", "create"}
		if load(t).Networks[n].Internal {
			args = append(args, "--internal")
		}
		for k, v := range f.Networks[n].DriverOpts {
			args = append(args, "-o", k+"="+v)
		}
		docker(t, append(args, s.prefix+n)...)
		cleanup(t, "network", "rm", s.prefix+n)
	}
	return s
}

// start runs a container on networks with sh -c script and returns its
// addresses, with the sandboxes' runtime on a sandbox network; mount is a
// host file it gets at /mounted, if any.
func (s *isolation) start(name string, networks []string, mount, script string) []string {
	s.t.Helper()
	full := s.prefix + name
	run := []string{"run", "-d", "--name", full, "--network", s.prefix + networks[0], "--network-alias", name}
	if strings.HasPrefix(networks[0], "sandboxes-") {
		run = append(run, "--runtime", s.runtime)
	}
	if mount != "" {
		run = append(run, "-v", mount+":/mounted:ro")
	}
	docker(s.t, append(run, "--entrypoint", "sh", s.image, "-c", script)...)
	cleanup(s.t, "rm", "-f", full)
	for _, n := range networks[1:] {
		docker(s.t, "network", "connect", "--alias", name, s.prefix+n, full)
	}
	return strings.Fields(docker(s.t, "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", full))
}

// sandbox runs script in a sandbox-like container on network and returns
// its output, one line per success.
func (s *isolation) sandbox(network, script string, args ...string) []string {
	s.t.Helper()
	run := []string{"run", "--rm", "--runtime", s.runtime, "--network", s.prefix + network, "--entrypoint", "sh", s.image, "-c", script, "probe"}
	return strings.Fields(docker(s.t, append(run, args...)...))
}

// reach returns the host:port targets a sandbox on network connects to.
func (s *isolation) reach(network string, targets []string) []string {
	return s.sandbox(network, `for t in "$@"; do if nc -z -w 1 "${t%:*}" "${t##*:}" 2>/dev/null; then echo "$t"; fi; done`, targets...)
}

// fetch returns the http URLs a sandbox on network gets through proxy.
func (s *isolation) fetch(network, proxy string, urls ...string) []string {
	script := `for u in "$@"; do if http_proxy=` + proxy + ` timeout 10 wget -q -O /dev/null "$u" 2>/dev/null; then echo "$u"; fi; done`
	return s.sandbox(network, script, urls...)
}

// build compiles args (go build or go test -c) for the Docker host into
// a file it returns.
func (s *isolation) build(args ...string) string {
	s.t.Helper()
	arch := map[string]string{"aarch64": "arm64", "x86_64": "amd64"}[docker(s.t, "info", "--format", "{{.Architecture}}")]
	bin := filepath.Join(s.t.TempDir(), "bin")
	build := exec.CommandContext(s.t.Context(), "go", append(append(slices.Clone(args[:len(args)-1]), "-o", bin), args[len(args)-1])...)
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		s.t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// aiyori is Aiyori's binary for the Docker host, built once.
func (s *isolation) aiyori() string {
	if s.bin == "" {
		s.bin = s.build("build", "../../cmd/aiyori")
	}
	return s.bin
}

// proxy runs Aiyori's sandbox-proxy role as compose.yaml does and
// returns its address on the internet sandboxes' network.
func (s *isolation) proxy() string {
	s.t.Helper()
	bin := s.aiyori()
	addrs := s.start("sandbox-proxy", []string{"egress", "sandboxes-internet-1", "sandboxes-internet-2"}, bin, "exec /mounted sandbox-proxy")
	address := fmt.Sprintf("{{(index .NetworkSettings.Networks %q).IPAddress}}", s.prefix+"sandboxes-internet-1")
	ip := docker(s.t, "inspect", "-f", address, s.prefix+"sandbox-proxy")
	if !slices.Contains(addrs, ip) {
		s.t.Fatalf("proxy at %v, not %s", addrs, ip)
	}
	return ip
}

// An offline sandbox reaches nothing, DNS included. An internet sandbox
// reaches public addresses only through the proxy and never a private or
// metadata address, nor directly anything. Neither reaches a service of
// Aiyori, the host or another sandbox, while each server reaches its
// own sandbox's execd. The listeners answer from their own networks, so
// a failed probe is the network's doing (docs/explanation/agent-tools.md).
func TestASandboxReachesOnlyWhatItsKindAllows(t *testing.T) {
	s := newIsolation(t)
	listen := func(port int) string { return fmt.Sprintf("while true; do nc -l -p %d -e true; done", port) }
	services := map[string]int{"postgres": 5432, "redis": 6379, "api": 8443}
	var private []string
	for name, port := range services {
		private = append(private, fmt.Sprintf("%s:%d", name, port))
		for _, ip := range s.start(name, wantNetworks[name], "", listen(port)) {
			private = append(private, fmt.Sprintf("%s:%d", ip, port))
		}
	}
	proxy := s.proxy()
	outside := []string{"1.1.1.1:443", "1.1.1.1:80", "169.254.169.254:80", "100.100.100.200:80", "10.0.0.1:80", "192.168.0.1:80", proxy + ":3128"}
	if reached := s.reach("sandboxes-1", append(slices.Clone(private), outside...)); len(reached) > 0 {
		t.Errorf("an offline sandbox reached %v", reached)
	}
	got := s.sandbox("sandboxes-1", `timeout 5 nslookup example.com >/dev/null 2>&1 && echo docker; `+
		`timeout 5 nslookup example.com 9.9.9.9 >/dev/null 2>&1 && echo direct; true`)
	if len(got) > 0 {
		t.Errorf("an offline sandbox resolved a name through %v", got)
	}
	if reached := s.reach("sandboxes-internet-1", append(slices.Clone(private), outside[:6]...)); len(reached) > 0 {
		t.Errorf("an internet sandbox reached %v without the proxy", reached)
	}
	proxyURL := "http://" + proxy + ":3128"
	refused := []string{"http://169.254.169.254/latest/meta-data/", "http://100.100.100.200/", "http://10.0.0.1/", "http://api:8443/"}
	for _, p := range private {
		refused = append(refused, "http://"+p+"/")
	}
	if got := s.fetch("sandboxes-internet-1", proxyURL, append(refused, "http://example.com/")...); !slices.Equal(got, []string{"http://example.com/"}) {
		t.Errorf("through the proxy an internet sandbox got %v, want only http://example.com/", got)
	}
	for network, target := range map[string]string{"db": "postgres:5432", "cache": "redis:6379", "edge": "api:8443"} {
		if reached := s.reach(network, []string{target}); !slices.Equal(reached, []string{target}) {
			t.Errorf("from %s, %s did not answer", network, target)
		}
	}
	s.apart(proxyURL)
	if s.runtime != "runsc" {
		t.Log("probed with runc: run this where runsc is installed to probe as sandboxes run")
	}
}

// apart checks that no sandbox reaches a port another sandbox listens on,
// each on its server's network, nor through the proxy, while each
// server, on sandbox-control and its sandbox's network as compose.yaml
// puts it, still reaches its own sandbox's execd (docs/explanation/agent-tools.md).
func (s *isolation) apart(proxyURL string) {
	s.t.Helper()
	const execd = 44772
	networks := []string{"sandboxes-1", "sandboxes-2", "sandboxes-internet-1", "sandboxes-internet-2"}
	listeners := map[string]string{}
	for i, n := range networks {
		ip := s.start(fmt.Sprintf("execd-%d", i), []string{n}, "", fmt.Sprintf("while true; do nc -l -p %d -e true; done", execd))[0]
		listeners[n] = fmt.Sprintf("%s:%d", ip, execd)
	}
	for i, n := range networks {
		server := s.start(fmt.Sprintf("server-%d", i), []string{"sandbox-control", n}, "", "sleep 600")
		if len(server) != 2 {
			s.t.Fatalf("server %d at %v", i, server)
		}
		target := listeners[n]
		out := docker(s.t, "exec", s.prefix+fmt.Sprintf("server-%d", i), "sh", "-c",
			fmt.Sprintf("nc -z -w 2 %s %s && echo reached || true", target[:strings.LastIndex(target, ":")], target[strings.LastIndex(target, ":")+1:]))
		if out != "reached" {
			s.t.Errorf("the server on %s did not reach its sandbox's execd", n)
		}
		var others []string
		for _, m := range networks {
			if m != n {
				others = append(others, listeners[m])
			}
		}
		if reached := s.reach(n, others); len(reached) > 0 {
			s.t.Errorf("a sandbox on %s reached another sandbox at %v", n, reached)
		}
	}
	var urls []string
	for _, l := range listeners {
		urls = append(urls, "http://"+l+"/")
	}
	if got := s.fetch("sandboxes-internet-1", proxyURL, urls...); len(got) > 0 {
		s.t.Errorf("through the proxy an internet sandbox got %v", got)
	}
}
