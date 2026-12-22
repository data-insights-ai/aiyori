// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"cmp"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type selector struct {
	MatchLabels      map[string]string `yaml:"matchLabels"`
	MatchExpressions []any             `yaml:"matchExpressions"`
}

type rule struct {
	From  []peer       `yaml:"from"`
	To    []peer       `yaml:"to"`
	Ports []policyPort `yaml:"ports"`
}

type policyPort struct {
	Port     int    `yaml:"port"`
	Protocol string `yaml:"protocol"`
}

type peer struct {
	PodSelector       *selector `yaml:"podSelector"`
	NamespaceSelector *selector `yaml:"namespaceSelector"`
	IPBlock           *struct {
		CIDR   string   `yaml:"cidr"`
		Except []string `yaml:"except"`
	} `yaml:"ipBlock"`
}

// composeOnlyNetworks are the networks a service joins on Compose alone
// (ADR 0021): a server's route to Docker, which is the Kubernetes API
// here, and the sandboxes' networks, which are namespaces of their own
// (sandbox/namespaces/networkpolicies.yaml, sandbox_test.go).
var composeOnlyNetworks = map[string][]string{
	"opensandbox-1":          {"docker-api", "sandboxes-1"},
	"opensandbox-2":          {"docker-api", "sandboxes-2"},
	"opensandbox-internet-1": {"docker-api", "sandboxes-internet-1"},
	"opensandbox-internet-2": {"docker-api", "sandboxes-internet-2"},
	"sandbox-proxy":          {"sandboxes-internet-1", "sandboxes-internet-2"},
}

// networkLabel marks a pod as a member of the Compose network it names.
const networkLabel = "network.aiyori.io/"

// listeners are the ports each service serves on each Compose network:
// there its members reach it, and nowhere else. On Compose a network lets
// its members reach every port of each other; Kubernetes narrows that to
// these.
var listeners = map[string]map[string][]string{
	"edge":     {"api": {"8443/TCP"}},
	"work-api": {"api": {"8443/TCP"}},
	"db":       {"postgres": {"5432/TCP"}},
	"cache":    {"redis": {"6379/TCP"}},
	"monitor": {
		"api": {"9090/TCP"}, "work": {"9090/TCP"}, "collector": {"4317/TCP"}, "alertmanager": {"9093/TCP"},
		"postgres-exporter": {"9187/TCP"}, "node-exporter": {"9100/TCP"}, "blackbox-exporter": {"9115/TCP"},
	},
	"public": {"web": {"8443/TCP", "8443/UDP"}},
	"sandbox-control": {
		"opensandbox-1": {"8080/TCP"}, "opensandbox-2": {"8080/TCP"}, "opensandbox-internet-1": {"8080/TCP"}, "opensandbox-internet-2": {"8080/TCP"},
	},
	"redis-metrics":        {"redis-exporter": {"9121/TCP"}},
	"sandboxes-internet-1": {"sandbox-proxy": {"3128/TCP"}},
}

// probes are the connections one workload alone makes to a listener that
// serves everyone: blackbox-exporter reads the public certificate from
// web on edge, where the api may not connect to web.
var probes = map[string]map[string][]string{"blackbox-exporter": {"web": {"8443/TCP"}}}

// Each pod carries the label of exactly the Compose networks its service
// joins, so the policies, which select by them, apply as Compose's networks.
func TestEveryWorkloadSitsOnItsComposeNetworks(t *testing.T) {
	t.Parallel()
	f := compose(t)
	for name, w := range everyWorkload(t) {
		var got []string
		for label := range w.labels {
			if network, ok := strings.CutPrefix(label, networkLabel); ok {
				got = append(got, network)
			}
		}
		slices.Sort(got)
		if kubernetesOnly[name] != "" {
			// deploy.sh's Jobs reach the database and nothing else; first-admin
			// mails its link through the mail server, as the api does, and
			// restore-check reads only its input and the volume.
			want := []string{"db"}
			switch name {
			case "first-admin":
				want = []string{"db", "egress"}
			case "restore-check":
				want = nil
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: networks %v, want %v", name, got, want)
			}
			continue
		}
		s, ok := f.Services[name]
		if !ok {
			t.Errorf("%s: no Compose service of that name", name)
			continue
		}
		want := slices.DeleteFunc(networks(s.Networks), func(n string) bool { return slices.Contains(composeOnlyNetworks[name], n) })
		if !slices.Equal(got, want) {
			t.Errorf("%s: networks %v, want compose's %v", name, got, want)
		}
	}
}

// Every container port is a listener's port on a network of its service,
// so the table above covers each.
func TestEveryPortIsAListenersPort(t *testing.T) {
	t.Parallel()
	for name, w := range everyWorkload(t) {
		for _, c := range w.pod.Containers {
			for _, p := range c.Ports {
				port := portOf(p.ContainerPort, p.Protocol)
				if !slices.ContainsFunc(slices.Collect(maps.Values(listeners)), func(l map[string][]string) bool {
					return slices.Contains(l[name], port)
				}) {
					t.Errorf("%s: port %s is no listener's", name, port)
				}
			}
		}
	}
}

// Within each build two pods connect exactly when their services share a
// Compose network on which the target listens on that port.
func TestPoliciesAllowExactlyComposesEdges(t *testing.T) {
	t.Parallel()
	for _, b := range []string{"base", "overlays/dev", "overlays/production"} {
		t.Run(b, func(t *testing.T) {
			t.Parallel()
			policies := ofKind(render(t, b), "NetworkPolicy")
			pods := workloads(t, b)
			for _, from := range pods {
				for _, to := range pods {
					checkEdges(t, policies, from, to)
				}
			}
		})
	}
}

func checkEdges(t *testing.T, policies []object, from, to workload) {
	t.Helper()
	if from.name == to.name {
		return
	}
	for _, c := range to.pod.Containers {
		for _, p := range c.Ports {
			port := portOf(p.ContainerPort, p.Protocol)
			want := sharesListener(from, to, port)
			got := allows(policies, from, to, port, "Egress") && allows(policies, to, from, port, "Ingress")
			if got != want {
				t.Errorf("%s → %s:%s allowed %v, want %v", from.name, to.name, port, got, want)
			}
		}
	}
}

func sharesListener(from, to workload, port string) bool {
	if slices.Contains(probes[from.name][to.name], port) {
		return true
	}
	for network, served := range listeners {
		if from.labels[networkLabel+network] == "true" && to.labels[networkLabel+network] == "true" && slices.Contains(served[to.name], port) {
			return true
		}
	}
	return false
}

// allows says whether a policy of the given type that selects pod lets
// it reach (Egress) or be reached by (Ingress) other on port; a pod no
// policy of that type selects is unrestricted, as in Kubernetes.
func allows(policies []object, pod, other workload, port, direction string) bool {
	selected := false
	for _, p := range policies {
		if !slices.Contains(p.Spec.PolicyTypes, direction) || !matches(p.Spec.PodSelector, pod.labels) {
			continue
		}
		selected = true
		rules := p.Spec.Egress
		if direction == "Ingress" {
			rules = p.Spec.Ingress
		}
		if slices.ContainsFunc(rules, func(r rule) bool { return ruleAllows(r, direction, other, port) }) {
			return true
		}
	}
	return !selected
}

func ruleAllows(r rule, direction string, other workload, port string) bool {
	if len(r.Ports) > 0 && !slices.ContainsFunc(r.Ports, func(p policyPort) bool {
		return portOf(p.Port, p.Protocol) == port
	}) {
		return false
	}
	peers := r.To
	if direction == "Ingress" {
		peers = r.From
	}
	// No peer is every source or destination, the public one included.
	return len(peers) == 0 || slices.ContainsFunc(peers, func(p peer) bool {
		return p.NamespaceSelector == nil && p.IPBlock == nil && p.PodSelector != nil && matches(*p.PodSelector, other.labels)
	})
}

func matches(s selector, labels map[string]string) bool {
	for k, v := range s.MatchLabels {
		if labels[k] != v {
			return false
		}
	}
	return true
}

func portOf(port int, protocol string) string {
	return fmt.Sprintf("%d/%s", port, cmp.Or(protocol, "TCP"))
}

// What leaves the namespace: the cluster's DNS for every pod, the internet
// for compose's egress members alone, without the cluster's and private
// ranges and the metadata services (ADR 0013), and an external database
// or cache for the members of db and cache on their port. Only web is
// reached from outside.
func TestOnlyComposesOutboundNetworksLeaveTheNamespace(t *testing.T) {
	t.Parallel()
	for _, b := range builds {
		for _, p := range ofKind(render(t, b), "NetworkPolicy") {
			for _, r := range p.Spec.Egress {
				checkOutbound(t, p, r)
			}
			for _, r := range p.Spec.Ingress {
				checkInbound(t, p, r)
			}
			if len(p.Spec.PodSelector.MatchExpressions) > 0 {
				t.Errorf("%s: selects by expressions; the test reads labels only", p.Metadata.Name)
			}
		}
	}
}

// checkInbound: only web is reached from anywhere, nothing from outside
// the namespace but sandbox-proxy, from the internet sandboxes' namespace
// on its port.
func checkInbound(t *testing.T, p object, r rule) {
	t.Helper()
	if len(r.From) == 0 && p.Spec.PodSelector.MatchLabels["app.kubernetes.io/name"] != "web" {
		t.Errorf("%s: reached from anywhere", p.Metadata.Name)
	}
	proxy := p.Spec.PodSelector.MatchLabels["app.kubernetes.io/name"] == "sandbox-proxy" && len(r.Ports) == 1 && r.Ports[0].Port == 3128
	for _, from := range r.From {
		if proxy && from.IPBlock == nil && from.PodSelector == nil && from.NamespaceSelector != nil &&
			isSandboxNamespace(from.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"], "internet") {
			continue
		}
		if isPlatformMonitor(from) && monitoredPorts[p.Spec.PodSelector.MatchLabels["app.kubernetes.io/name"]] == portsOf(r) {
			continue
		}
		if from.IPBlock != nil || from.NamespaceSelector != nil {
			t.Errorf("%s: reached from outside the namespace", p.Metadata.Name)
		}
	}
}

// monitoredPorts are the metrics ports the platform's Prometheus may
// scrape of an instance on a shared platform (ADR 0034), by workload.
var monitoredPorts = map[string]string{"api": "9090", "work": "9090", "redis-exporter": "9121"}

// isPlatformMonitor: the peer is the platform's Prometheus, its pods in
// the platform's monitoring namespace alone.
func isPlatformMonitor(from peer) bool {
	return from.IPBlock == nil && from.NamespaceSelector != nil && from.PodSelector != nil &&
		fmt.Sprint(from.NamespaceSelector.MatchLabels) == "map[kubernetes.io/metadata.name:aiyori-monitoring]" &&
		fmt.Sprint(from.PodSelector.MatchLabels) == "map[app.kubernetes.io/name:prometheus]"
}

// portsOf is the rule's ports, comma-separated.
func portsOf(r rule) string {
	var ports []string
	for _, p := range r.Ports {
		ports = append(ports, strconv.Itoa(p.Port))
	}
	return strings.Join(ports, ",")
}

// internal are the ranges no egress to the internet may reach.
var internal = []string{
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16", "127.0.0.0/8",
	"fc00::/7", "fe80::/10", "::1/128", "fd00:ec2::/32",
}

func checkOutbound(t *testing.T, p object, r rule) {
	t.Helper()
	member := p.Spec.PodSelector.MatchLabels
	for _, to := range r.To {
		switch {
		case sandboxServerEdge(member, r, to):
		case to.NamespaceSelector != nil:
			if p.Metadata.Name != "dns" || to.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != "kube-system" ||
				to.PodSelector == nil || to.PodSelector.MatchLabels["k8s-app"] != "kube-dns" {
				t.Errorf("%s: reaches another namespace than the DNS's", p.Metadata.Name)
			}
		case to.IPBlock != nil && member[networkLabel+"egress"] == "true":
			cidr := netip.MustParsePrefix(to.IPBlock.CIDR)
			for _, closed := range internal {
				if c := netip.MustParsePrefix(closed); c.Addr().Is4() == cidr.Addr().Is4() && !slices.Contains(to.IPBlock.Except, closed) {
					t.Errorf("%s: the internet egress reaches %s", p.Metadata.Name, closed)
				}
			}
		case to.IPBlock != nil:
			checkExternal(t, p, r, member)
		}
	}
}

// sandboxNamespaces are the namespaces of each kind of server's sandboxes.
var sandboxNamespaces = map[string]string{"offline": "aiyori-sandbox", "internet": "aiyori-sandbox-internet"}

// isSandboxNamespace: name is the namespace of the kind's sandboxes, or an
// instance's on a shared cluster, aiyori-<instance>-sandbox (ADR 0034).
func isSandboxNamespace(name, kind string) bool {
	want := sandboxNamespaces[kind]
	return name == want || strings.HasPrefix(name, "aiyori-") && strings.HasSuffix(name, strings.TrimPrefix(want, "aiyori"))
}

// sandboxServerEdge is a server's way to its sandboxes' execd, in their
// namespace alone, or to the Kubernetes API, an address the overlay sets.
func sandboxServerEdge(member map[string]string, r rule, to peer) bool {
	kind := member["aiyori.io/sandbox-server"]
	if len(member) != 1 || kind == "" || len(r.Ports) != 1 {
		return false
	}
	if to.NamespaceSelector != nil {
		return to.PodSelector == nil && to.IPBlock == nil && r.Ports[0].Port == 44772 &&
			isSandboxNamespace(to.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"], kind)
	}
	return to.IPBlock != nil && r.Ports[0].Port == 6443 && netip.MustParsePrefix(to.IPBlock.CIDR).Addr().IsPrivate()
}

// An address outside the cluster that is not the internet is the external
// PostgreSQL or Redis, for db's or cache's members on its listener's port.
func checkExternal(t *testing.T, p object, r rule, member map[string]string) {
	t.Helper()
	for network, server := range map[string]string{"db": "postgres", "cache": "redis"} {
		if len(member) == 1 && member[networkLabel+network] == "true" && len(r.Ports) == 1 &&
			slices.Contains(listeners[network][server], portOf(r.Ports[0].Port, r.Ports[0].Protocol)) {
			return
		}
	}
	t.Errorf("%s: reaches an address outside the cluster for %v", p.Metadata.Name, member)
}

// redis-exporter admits any certificate of the internal CA, so its only
// way in names the Prometheus pod, and blackbox-exporter alone has a way
// to web on edge (Compose's redis-metrics and ADR 0004).
func TestOnlyPrometheusReachesRedisExporter(t *testing.T) {
	t.Parallel()
	want := map[string]struct{ pod, direction, peer string }{
		"redis-metrics-redis-exporter-ingress": {"redis-exporter", "Ingress", "prometheus"},
		"redis-metrics-redis-exporter-egress":  {"prometheus", "Egress", "redis-exporter"},
		"edge-web-egress":                      {"blackbox-exporter", "Egress", "web"},
	}
	for _, p := range ofKind(render(t, "base"), "NetworkPolicy") {
		w, ok := want[p.Metadata.Name]
		if !ok {
			continue
		}
		delete(want, p.Metadata.Name)
		rules, peers := p.Spec.Ingress, func(r rule) []peer { return r.From }
		if w.direction == "Egress" {
			rules, peers = p.Spec.Egress, func(r rule) []peer { return r.To }
		}
		named := func(s selector, name string) bool {
			return len(s.MatchLabels) == 1 && s.MatchLabels["app.kubernetes.io/name"] == name
		}
		if !named(p.Spec.PodSelector, w.pod) || len(rules) != 1 || len(peers(rules[0])) != 1 ||
			peers(rules[0])[0].PodSelector == nil || !named(*peers(rules[0])[0].PodSelector, w.peer) {
			t.Errorf("%s: %+v, want %s %s only with %s", p.Metadata.Name, p.Spec, w.pod, w.direction, w.peer)
		}
	}
	for name := range want {
		t.Errorf("no NetworkPolicy %s", name)
	}
}
