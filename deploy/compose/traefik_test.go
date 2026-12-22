// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/data-insights-ai/aiyori/deploy/compose/composefile"
)

// behindTraefik is compose.yaml with traefik.yaml laid over it, as a
// host behind Traefik runs it.
func behindTraefik(t *testing.T) composefile.File {
	t.Helper()
	f, err := composefile.Load("compose.yaml", "traefik.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// traefikHost is the .env of a host behind Traefik.
func traefikHost(name string) (string, bool) {
	v, ok := map[string]string{
		"PUBLIC_HOST": "chat.example.org", "PUBLIC_PORT": "443", "TRAEFIK_NETWORK": "routingnet", "TRAEFIK_ADDRESS": "172.30.0.5",
	}[name]
	return v, ok
}

// traefik.yaml changes web alone, and of web only what puts it behind
// Traefik: every other service, and so every property hardening_test.go
// checks of compose.yaml, stays as it is.
func TestTheTraefikOverlayChangesOnlyWeb(t *testing.T) {
	t.Parallel()
	base, merged := load(t), behindTraefik(t)
	if got, want := slices.Sorted(maps.Keys(merged.Services)), slices.Sorted(maps.Keys(base.Services)); !slices.Equal(got, want) {
		t.Fatalf("services %v, want %v", got, want)
	}
	for name, s := range merged.Services {
		if name != "web" && !reflect.DeepEqual(s, base.Services[name]) {
			t.Errorf("%s: traefik.yaml changes it", name)
		}
	}
	for name, n := range base.Networks {
		if !reflect.DeepEqual(merged.Networks[name], n) {
			t.Errorf("network %s: traefik.yaml changes it", name)
		}
	}
	web, was := merged.Services["web"], base.Services["web"]
	checkHardened(t, "web", web)
	web.Ports, was.Ports = nil, nil
	web.Networks = was.Networks
	web.Labels = nil
	for _, name := range []string{"HTTP_VERSIONS", "PROXY_PROTOCOL_FROM"} {
		delete(web.Environment, name)
	}
	if !reflect.DeepEqual(web, was) {
		t.Error("web: traefik.yaml changes more than its port, network, labels and Caddy's two settings")
	}
}

// web publishes nothing and joins the external network Traefik watches,
// named by TRAEFIK_NETWORK, which nothing else of Aiyori joins; Caddy
// serves no HTTP/3, which a TCP router cannot carry, and believes PROXY
// protocol headers only from Traefik's one address.
func TestBehindTraefikWebPublishesNothing(t *testing.T) {
	t.Parallel()
	f := behindTraefik(t)
	web := f.Services["web"]
	if len(web.Ports) > 0 {
		t.Errorf("web publishes %v", web.Ports)
	}
	if got := networkNames(t, web.Networks); !slices.Equal(got, []string{"edge", "public", "traefik"}) {
		t.Errorf("web's networks %v, want [edge public traefik]", got)
	}
	n := f.Networks["traefik"]
	if !n.External || !strings.HasPrefix(n.Name, "${TRAEFIK_NETWORK:?") {
		t.Errorf("network traefik %+v: want the external network ${TRAEFIK_NETWORK:?…}", n)
	}
	for name, s := range f.Services {
		if name != "web" && slices.Contains(networkNames(t, s.Networks), "traefik") {
			t.Errorf("%s joins Traefik's network", name)
		}
	}
	env := web.Env(traefikHost)
	want := map[string]string{"HTTP_VERSIONS": "h1 h2", "PROXY_PROTOCOL_FROM": "172.30.0.5/32"}
	for name, value := range want {
		if env[name] != value {
			t.Errorf("web's %s is %q, want %q", name, env[name], value)
		}
	}
}

// Traefik routes by the name the client asks for to web's port 8443
// and passes TLS through, so Caddy answers ACME's TLS-ALPN-01 challenge
// and the browser's TLS itself; the router and the service take their
// name from TRAEFIK_ROUTER, so two stacks can share one Traefik.
func TestBehindTraefikTLSPassesThroughToWeb(t *testing.T) {
	t.Parallel()
	labels := map[string]string{}
	for name, value := range behindTraefik(t).Services["web"].Labels {
		labels[composefile.Interpolate(name, traefikHost)] = composefile.Interpolate(value, traefikHost)
	}
	want := map[string]string{
		"traefik.enable":                                                 "true",
		"traefik.docker.network":                                         "routingnet",
		"traefik.tcp.routers.aiyori.rule":                                "HostSNI(`chat.example.org`)",
		"traefik.tcp.routers.aiyori.entrypoints":                         "websecure",
		"traefik.tcp.routers.aiyori.tls.passthrough":                     "true",
		"traefik.tcp.routers.aiyori.service":                             "aiyori",
		"traefik.tcp.services.aiyori.loadbalancer.server.port":           "8443",
		"traefik.tcp.services.aiyori.loadbalancer.proxyprotocol.version": "2",
	}
	if !maps.Equal(labels, want) {
		t.Errorf("web's labels\n%v\nwant\n%v", labels, want)
	}
}

// traefik.yaml names nothing beyond web's ports, environment, networks
// and labels and its own network, so a key the tests above do not read
// (pid, devices, sysctls, extra_hosts, a second service) cannot slip in.
func TestTheTraefikOverlayNamesOnlyWhatItMust(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("traefik.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Services map[string]map[string]any `yaml:"services"`
		Networks map[string]any            `yaml:"networks"`
	}
	var top map[string]any
	if err := yaml.Unmarshal(data, &top); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	keys := func(m map[string]any) []string { return slices.Sorted(maps.Keys(m)) }
	switch {
	case !slices.Equal(keys(top), []string{"networks", "services"}):
		t.Errorf("top-level keys %v, want [networks services]", keys(top))
	case !slices.Equal(slices.Sorted(maps.Keys(raw.Services)), []string{"web"}):
		t.Errorf("services %v, want [web]", slices.Sorted(maps.Keys(raw.Services)))
	case !slices.Equal(keys(raw.Services["web"]), []string{"environment", "labels", "networks", "ports"}):
		t.Errorf("web's keys %v, want [environment labels networks ports]", keys(raw.Services["web"]))
	case !slices.Equal(keys(raw.Networks), []string{"traefik"}):
		t.Errorf("networks %v, want [traefik]", keys(raw.Networks))
	}
}

// Caddy believes Traefik's PROXY protocol header by its address alone, so
// start refuses a TRAEFIK_NETWORK that holds any container but Traefik and
// web: one could take that address and name any client.
func TestBehindTraefikStartRefusesASharedNetwork(t *testing.T) {
	t.Parallel()
	origin, _ := originRepo(t)
	bin := releaseShims(t, origin, nil)
	for name, c := range map[string]struct {
		members string
		ok      bool
	}{
		"Traefik and web":   {"traefik 172.30.0.5/16\\naiyori-web-1 172.30.0.6/16\\n", true},
		"another container": {"traefik 172.30.0.5/16\\nblog 172.30.0.7/16\\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, host := newHost(t, "OLD")
			writeFile(t, filepath.Join(host, ".env"), "TRAEFIK_NETWORK=routingnet\nTRAEFIK_ADDRESS=172.30.0.5\n")
			cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "start")
			cmd.Env = append(hostEnv(bin), "NETWORK_MEMBERS="+c.members)
			out, err := cmd.CombinedOutput()
			if (err == nil) != c.ok || (!c.ok && !strings.Contains(string(out), "blog")) {
				t.Errorf("start: %v, want success %v:\n%s", err, c.ok, out)
			}
			if _, statErr := os.Stat(filepath.Join(root, "compose-calls")); !c.ok && statErr == nil {
				t.Error("ran Compose on a shared network")
			}
		})
	}
}
