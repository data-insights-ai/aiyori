// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// dockerSocket is the Docker API on the host: whoever holds it is root
// there.
const dockerSocket = "/var/run/docker.sock"

// openSandboxServers are OpenSandbox's servers, each with the Compose
// network of its own its sandboxes run on, one at a time (docs/explanation/agent-tools.md).
var openSandboxServers = map[string]string{
	"opensandbox-1":          "sandboxes-1",
	"opensandbox-2":          "sandboxes-2",
	"opensandbox-internet-1": "sandboxes-internet-1",
	"opensandbox-internet-2": "sandboxes-internet-2",
}

// internetNetworks are the networks of internet sandboxes, in the order
// of the work role's SANDBOX_INTERNET_PROXY.
var internetNetworks = []string{"sandboxes-internet-1", "sandboxes-internet-2"}

// sandboxService is what sandbox_test.go reads of a service.
type sandboxService struct {
	Volumes     []string          `yaml:"volumes"`
	Environment map[string]string `yaml:"environment"`
	Profiles    []string          `yaml:"profiles"`
	Networks    map[string]struct {
		Address string `yaml:"ipv4_address"`
	} `yaml:"networks"`
}

// The sandbox settings of compose.yaml that docs/explanation/agent-tools.md
// relies on.
type sandboxCompose struct {
	Services map[string]sandboxService `yaml:"services"`
	Networks map[string]struct {
		Name       string            `yaml:"name"`
		Internal   bool              `yaml:"internal"`
		DriverOpts map[string]string `yaml:"driver_opts"`
	} `yaml:"networks"`
}

// loadSandbox reads compose.yaml; a service whose networks are a list
// has none for this test, which reads only the mapped ones.
func loadSandbox(t *testing.T) sandboxCompose {
	t.Helper()
	data, err := os.ReadFile("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Services map[string]yaml.Node `yaml:"services"`
		Networks yaml.Node            `yaml:"networks"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	f := sandboxCompose{Services: map[string]sandboxService{}}
	if err := raw.Networks.Decode(&f.Networks); err != nil {
		t.Fatal(err)
	}
	for name, node := range raw.Services {
		var s sandboxService
		if err := node.Decode(&s); err != nil {
			var list struct {
				Volumes     []string          `yaml:"volumes"`
				Environment map[string]string `yaml:"environment"`
				Profiles    []string          `yaml:"profiles"`
			}
			if err := node.Decode(&list); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			s = sandboxService{Volumes: list.Volumes, Environment: list.Environment, Profiles: list.Profiles}
		}
		f.Services[name] = s
	}
	return f
}

// openSandboxConfig reads opensandbox/<name> as section.key to its value,
// quotes taken off: the files hold plain keys, numbers and strings only.
func openSandboxConfig(t *testing.T, name string) map[string]string {
	t.Helper()
	data, err := os.ReadFile("opensandbox/" + name)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	section := ""
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		switch {
		case line == "", strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "["):
			section = strings.Trim(line, "[]")
		default:
			key, value, _ := strings.Cut(line, "=")
			out[section+"."+strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return out
}

// Only docker-proxy holds the Docker socket, and it, the servers and the
// sandboxes' proxy start only with the profile sandbox, once the host has
// gVisor. The servers reach Docker through docker-proxy, which knows each
// by its address on docker-api and lets it use its own sandboxes'
// network alone, and the images sandboxes run (docs/explanation/agent-tools.md).
func TestOnlyTheDockerProxyHoldsTheDockerSocket(t *testing.T) {
	t.Parallel()
	f := loadSandbox(t)
	for name, s := range f.Services {
		_, server := openSandboxServers[name]
		holds := slices.ContainsFunc(s.Volumes, func(v string) bool { return strings.HasPrefix(v, dockerSocket+":") })
		if holds != (name == "docker-proxy") {
			t.Errorf("%s: holds the Docker socket %v", name, holds)
		}
		if (server || name == "sandbox-proxy" || name == "docker-proxy") && !slices.Equal(s.Profiles, []string{"sandbox"}) {
			t.Errorf("%s: profiles %v, want [sandbox]", name, s.Profiles)
		}
	}
	proxy := f.Services["docker-proxy"]
	var clients []string
	for name, network := range openSandboxServers {
		s := f.Services[name]
		if want := "tcp://" + proxy.Networks["docker-api"].Address + ":2375"; s.Environment["DOCKER_HOST"] != want {
			t.Errorf("%s: DOCKER_HOST %q, want %q", name, s.Environment["DOCKER_HOST"], want)
		}
		clients = append(clients, s.Networks["docker-api"].Address+"="+f.Networks[network].Name)
	}
	if got := strings.Split(proxy.Environment["DOCKER_PROXY_CLIENTS"], ","); !sameSet(got, clients) {
		t.Errorf("DOCKER_PROXY_CLIENTS %v, want %v", got, clients)
	}
	images := strings.Split(proxy.Environment["DOCKER_PROXY_IMAGES"], ",")
	execd := openSandboxConfig(t, "server.toml")["runtime.execd_image"]
	if !sameSet(images, []string{execd, defaultImage(t, "defaultSandboxImage"), defaultImage(t, "defaultBrowserImage")}) {
		t.Errorf("DOCKER_PROXY_IMAGES %v, want execd and the default sandbox and browser images", images)
	}
}

// sameSet reports whether a and b hold the same items.
func sameSet(a, b []string) bool {
	a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
	return slices.Equal(a, b)
}

// The sandboxes' networks are internal and give the host no address, so
// they lead nowhere. Each holds its server's one sandbox at a time and
// nothing else but, on an internet one, sandbox-proxy, their only way
// out, at the address the work role hands that server's scripts: no
// sandbox reaches another (docs/explanation/agent-tools.md).
func TestEachSandboxHasANetworkOfItsOwn(t *testing.T) {
	t.Parallel()
	f := loadSandbox(t)
	for _, n := range append(slices.Collect(maps.Values(openSandboxServers)), "sandbox-control") {
		net := f.Networks[n]
		if !net.Internal {
			t.Errorf("%s is not internal", n)
		}
		if n != "sandbox-control" && net.DriverOpts["com.docker.network.bridge.inhibit_ipv4"] != "true" {
			t.Errorf("%s gives the host an address", n)
		}
	}
	for name, s := range f.Services {
		for n := range s.Networks {
			server, isServer := openSandboxServers[name]
			ownNetwork := isServer && server == n
			proxy := name == "sandbox-proxy" && slices.Contains(internetNetworks, n)
			if strings.HasPrefix(n, "sandboxes-") && !ownNetwork && !proxy {
				t.Errorf("%s joins %s", name, n)
			}
		}
	}
	var proxies []string
	for _, n := range internetNetworks {
		proxies = append(proxies, "http://"+f.Services["sandbox-proxy"].Networks[n].Address+":3128")
	}
	if got := f.Services["work"].Environment["SANDBOX_INTERNET_PROXY"]; got != strings.Join(proxies, ",") {
		t.Errorf("work: SANDBOX_INTERNET_PROXY %q, the proxy is at %v", got, proxies)
	}
}

// Every sandbox runs with gVisor on its server's network; the server
// listens only at its address on sandbox-control and reaches execd at the
// sandbox's own address; nothing of the host is mounted into a sandbox.
// Images are pinned by digest; execd is not the sandbox's init.
func TestSandboxesRunWithGVisorOnTheNetworkOfTheirServer(t *testing.T) {
	t.Parallel()
	f := loadSandbox(t)
	cfg := openSandboxConfig(t, "server.toml")
	want := map[string]string{
		"docker.network_mode": "@NETWORK@", "server.host": "@HOST@",
		"secure_runtime.type": "gvisor", "secure_runtime.docker_runtime": "runsc", "storage.allowed_host_paths": "[]",
		"proxy.resolve_internal": "true", "docker.publish_host": "127.0.0.1",
		"runtime.execd_run_as_init": "false",
	}
	for key, value := range want {
		if cfg[key] != value {
			t.Errorf("server.toml: %s %q, want %q", key, cfg[key], value)
		}
	}
	if !pinnedImage.MatchString(cfg["runtime.execd_image"]) {
		t.Errorf("server.toml: execd_image %q is not pinned by digest", cfg["runtime.execd_image"])
	}
	for name, network := range openSandboxServers {
		s := f.Services[name]
		if !slices.Contains(s.Volumes, "./opensandbox/server.toml:/etc/opensandbox/server.toml:ro") {
			t.Errorf("%s does not run with server.toml", name)
		}
		host, net := s.Environment["SANDBOX_HOST"], s.Environment["SANDBOX_NETWORK"]
		if host == "" || host != s.Networks["sandbox-control"].Address || net == "" || net != f.Networks[network].Name {
			t.Errorf("%s: at %q on %q, want its address on sandbox-control and %s", name, host, net, network)
		}
	}
}

// defaultImage is the image the constant name of internal/modules/assistant/wire/sandbox.go
// holds: the one the work role runs scripts in unless SANDBOX_IMAGE names
// another, or browsers unless BROWSER_IMAGE does.
func defaultImage(t *testing.T, name string) string {
	t.Helper()
	source, err := os.ReadFile("../../internal/modules/assistant/wire/sandbox.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(name + ` = "([^"]+)"`).FindSubmatch(source)
	if m == nil {
		t.Fatalf("internal/modules/assistant/wire/sandbox.go names no %s", name)
	}
	return string(m[1])
}
