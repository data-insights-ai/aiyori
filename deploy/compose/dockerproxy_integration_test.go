// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package compose_test

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"uuid"
)

// at is the address host of network's subnet, which Docker chose.
func (s *isolation) at(network string, host byte) string {
	s.t.Helper()
	subnet := docker(s.t, "network", "inspect", "-f", "{{(index .IPAM.Config 0).Subnet}}", s.prefix+network)
	p, err := netip.ParsePrefix(subnet)
	if err != nil {
		s.t.Fatalf("subnet of %s: %v", network, err)
	}
	b := p.Addr().As4()
	b[3] = host
	return netip.AddrFrom4(b).String()
}

// fixed creates network again with the subnet Docker chose for it, so
// containers can have the fixed addresses compose.yaml gives them.
func (s *isolation) fixed(network string) {
	s.t.Helper()
	name := s.prefix + network
	subnet := docker(s.t, "network", "inspect", "-f", "{{(index .IPAM.Config 0).Subnet}}", name)
	internal := docker(s.t, "network", "inspect", "-f", "{{.Internal}}", name)
	docker(s.t, "network", "rm", name)
	args := []string{"network", "create", "--subnet", subnet}
	if internal == "true" {
		args = append(args, "--internal")
	}
	docker(s.t, append(args, name)...)
}

// pulled pulls ref unless the host has it, and removes it after the test
// if it pulled it.
func (s *isolation) pulled(ref string) {
	s.t.Helper()
	if exec.CommandContext(s.t.Context(), "docker", "image", "inspect", ref).Run() == nil {
		return
	}
	docker(s.t, "pull", "-q", ref)
	cleanup(s.t, "image", "rm", ref)
}

// emptied removes, after the test, what is left on network: the
// sandboxes of a server that failed.
func (s *isolation) emptied(network string) {
	s.t.Cleanup(func() {
		ctx := context.WithoutCancel(s.t.Context())
		out, _ := exec.CommandContext(ctx, "docker", "ps", "-aq", "--filter", "network="+s.prefix+network).Output()
		for id := range strings.FieldsSeq(string(out)) {
			_ = exec.CommandContext(ctx, "docker", "rm", "-f", id).Run()
		}
	})
}

// file writes content to a file of its own the containers may read.
func (s *isolation) file(name, content string) string {
	s.t.Helper()
	p := filepath.Join(s.t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		s.t.Fatal(err)
	}
	return p
}

// dockerProxy runs Aiyori's docker-proxy role as compose.yaml does, the
// one holder of the Docker socket, for a server at client whose
// sandboxes run on sandboxes-1, and returns its address.
func (s *isolation) dockerProxy(client string, images ...string) string {
	s.t.Helper()
	gid := docker(s.t, "run", "--rm", "-v", dockerSocket+":/s", "--entrypoint", "stat", s.image, "-c", "%g", "/s")
	ip := s.at("docker-api", 2)
	name := s.prefix + "docker-proxy"
	docker(s.t, "run", "-d", "--name", name, "--network", s.prefix+"docker-api", "--ip", ip, "--user", "65532:65532",
		"--group-add", gid, "--read-only", "--cap-drop", "ALL", "-v", s.aiyori()+":/aiyori:ro", "-v", dockerSocket+":"+dockerSocket,
		"-e", "DOCKER_PROXY_CLIENTS="+client+"="+s.prefix+"sandboxes-1", "-e", "DOCKER_PROXY_IMAGES="+strings.Join(images, ","),
		"-e", "DOCKER_PROXY_RUNTIME="+s.runtime, "--entrypoint", "/aiyori", s.image, "docker-proxy")
	cleanup(s.t, "rm", "-f", name)
	return ip
}

// server runs OpenSandbox's server as compose.yaml does, with
// server.toml and start.sh, on sandbox-control, sandboxes-1 and
// docker-api, and returns its address on sandbox-control.
func (s *isolation) server(proxy, key string) (control, api string) {
	s.t.Helper()
	compose := load(s.t)
	image := compose.Services["opensandbox-1"].Image
	s.pulled(image)
	cfg, err := os.ReadFile("opensandbox/server.toml")
	if err != nil {
		s.t.Fatal(err)
	}
	if s.runtime != "runsc" {
		cfg = regexp.MustCompile(`(?s)\[secure_runtime\].*?\n\n`).ReplaceAll(cfg, nil)
	}
	start, err := filepath.Abs("opensandbox/start.sh")
	if err != nil {
		s.t.Fatal(err)
	}
	control, api = s.at("sandbox-control", 10), s.at("docker-api", 10)
	name := s.prefix + "opensandbox"
	docker(s.t, "create", "--name", name, "--network", s.prefix+"sandbox-control", "--ip", control, "--user", "65532:65532",
		"--read-only", "--tmpfs", "/tmp", "--cap-drop", "ALL", "-e", "HOME=/tmp", "-e", "DOCKER_HOST=tcp://"+proxy+":2375",
		"-e", "SANDBOX_HOST="+control, "-e", "SANDBOX_NETWORK="+s.prefix+"sandboxes-1", "-e", "OPENSANDBOX_SERVER_API_KEY_FILE=/run/key",
		"-v", s.file("key", key)+":/run/key:ro", "-v", s.file("server.toml", string(cfg))+":/etc/opensandbox/server.toml:ro",
		"-v", start+":/usr/local/bin/start.sh:ro", "--entrypoint", "/bin/sh", image, "/usr/local/bin/start.sh")
	cleanup(s.t, "rm", "-f", name)
	docker(s.t, "network", "connect", "--ip", api, s.prefix+"docker-api", name)
	docker(s.t, "network", "connect", s.prefix+"sandboxes-1", name)
	docker(s.t, "start", name)
	return control, api
}

// status is the HTTP status a probe in the server's network namespace,
// so at its address, gets from the docker proxy for method and path.
func (s *isolation) status(proxy, method, path, body string) string {
	s.t.Helper()
	post := ""
	if method == http.MethodPost {
		post = "--post-data '" + body + "' --header 'Content-Type: application/json'"
	}
	script := fmt.Sprintf(`wget -S -O /dev/null %s 'http://%s:2375%s' 2>&1 | grep -o 'HTTP/1.1 [0-9]*' | tail -1`, post, proxy, path)
	return docker(s.t, "run", "--rm", "--network", "container:"+s.prefix+"opensandbox", "--entrypoint", "sh", s.image, "-c", script)
}

// OpenSandbox's server runs a script through Aiyori's docker proxy, the
// only holder of the Docker socket, and the proxy refuses it what
// OpenSandbox does not need: volumes, exec in another container, a
// privileged container. A sandbox reaches neither its server, on any
// port it listens on, nor the docker proxy (docs/explanation/agent-tools.md).
func TestTheServerReachesDockerOnlyThroughItsProxy(t *testing.T) {
	s := newIsolation(t)
	s.fixed("docker-api")
	s.fixed("sandbox-control")
	s.emptied("sandboxes-1")
	execd := openSandboxConfig(t, "server.toml")["runtime.execd_image"]
	s.pulled(execd)
	sandboxImage := defaultImage(t, "defaultSandboxImage")
	s.pulled(sandboxImage)
	key := uuid.NewV7().String()
	proxy := s.dockerProxy(s.at("docker-api", 10), execd, sandboxImage)
	control, _ := s.server(proxy, key)
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range []string{"opensandbox", "docker-proxy"} {
				out, _ := exec.CommandContext(context.WithoutCancel(t.Context()), "docker", "logs", "--tail", "40", s.prefix+c).CombinedOutput()
				t.Logf("%s:\n%s", c, out)
			}
		}
	})
	// The client's own test runs a script, as the work role does.
	helper := s.build("test", "-c", "-tags", "integration", "../../internal/modules/assistant/internal/sandbox/opensandbox")
	out := docker(t, "run", "--rm", "--network", s.prefix+"sandbox-control", "-v", helper+":/helper:ro",
		"-e", "AIYORI_HELPER_SERVER=http://"+control+":8080", "-e", "AIYORI_HELPER_KEY="+key, "-e", "AIYORI_HELPER_IMAGE="+sandboxImage,
		"--entrypoint", "/helper", s.image, "-test.run", "^TestHelperRunsAScript$", "-test.v")
	if !strings.Contains(out, "OUTPUT: hello from 65534") {
		t.Errorf("the script did not run through the proxy:\n%s", out)
	}
	if left := docker(t, "ps", "-aq", "--filter", "network="+s.prefix+"sandboxes-1"); len(strings.Fields(left)) != 1 {
		t.Errorf("sandboxes left on the server's network: %s", left)
	}
	if reached := s.reach("sandboxes-1", s.serverPorts(control, proxy)); len(reached) > 0 {
		t.Errorf("a sandbox reached its server or the docker proxy at %v", reached)
	}
	privileged := `{"Image":"` + s.image + `","HostConfig":{"NetworkMode":"` + s.prefix + `sandboxes-1","Runtime":"` + s.runtime + `","Privileged":true}}`
	for _, refused := range []struct{ method, path, body string }{
		{http.MethodGet, "/volumes", ""},
		{http.MethodPost, "/containers/" + s.prefix + "docker-proxy/exec", `{"Cmd":["id"]}`},
		{http.MethodPost, "/containers/create", privileged},
	} {
		if got := s.status(proxy, refused.method, refused.path, refused.body); got != "HTTP/1.1 403" {
			t.Errorf("%s %s: %q, want 403", refused.method, refused.path, got)
		}
	}
	if got := s.status(proxy, http.MethodGet, "/_ping", ""); got != "HTTP/1.1 200" {
		t.Errorf("ping: %q", got)
	}
}

// serverPorts are what a sandbox on sandboxes-1 must not reach: every
// port the server listens on, at its address on the sandboxes' network
// and on sandbox-control, and the docker proxy.
func (s *isolation) serverPorts(control, proxy string) []string {
	s.t.Helper()
	name := s.prefix + "opensandbox"
	own := docker(s.t, "inspect", "-f", fmt.Sprintf("{{(index .NetworkSettings.Networks %q).IPAddress}}", s.prefix+"sandboxes-1"), name)
	targets := []string{control + ":8080", proxy + ":2375"}
	for line := range strings.Lines(docker(s.t, "exec", name, "cat", "/proc/net/tcp", "/proc/net/tcp6")) {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != "0A" { // listening sockets only
			continue
		}
		_, hexPort, _ := strings.Cut(f[1], ":")
		port, err := strconv.ParseUint(hexPort, 16, 16)
		if err != nil {
			s.t.Fatalf("listener %q: %v", f[1], err)
		}
		targets = append(targets, fmt.Sprintf("%s:%d", own, port), fmt.Sprintf("%s:%d", control, port))
	}
	if len(targets) < 4 {
		s.t.Fatalf("the server listens on nothing: %v", targets)
	}
	return targets
}
