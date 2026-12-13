// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package docker

import (
	"encoding/json/v2"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	server   = "10.213.11.10:40000"
	network  = "aiyori-sandboxes-1"
	execd    = "opensandbox/execd@sha256:1"
	pythonID = "python@sha256:2"
)

// container is what the fake Docker knows of a container.
type fakeContainer struct{ network, label, runtime, image string }

// docker fakes the Docker API on a unix socket: containers by id, how
// many the server has, the requests that reached it and the last create.
type docker struct {
	mu         sync.Mutex
	reached    []string
	created    map[string]any
	containers int
	// pulled is the image a pull asked Docker for, as Docker reads its
	// form, and pullBody what its body held.
	pulled, pullBody string
}

var containers = map[string]fakeContainer{
	"mine":         {network, network, "runsc", pythonID},
	"unstamped":    {network, "", "runsc", pythonID},
	"runc":         {network, network, "", pythonID},
	"foreign":      {network, network, "runsc", "alpine"},
	"theirs":       {"aiyori-sandboxes-2", "aiyori-sandboxes-2", "runsc", pythonID},
	"aiyori-api-1": {"aiyori_db", "", "", "aiyori"},
}

func (d *docker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r.URL.Path = strings.TrimPrefix(r.URL.Path, "/v1.47")
	d.reached = append(d.reached, r.Method+" "+r.URL.Path)
	switch {
	case r.URL.Path == "/containers/json" && r.URL.Query().Get("filters") != "":
		_ = json.MarshalWrite(w, make([]map[string]string, d.containers))
	case r.URL.Path == "/containers/json":
		var all []map[string]any
		for id, c := range containers {
			all = append(all, map[string]any{"Id": id, "Labels": map[string]string{serverLabel: c.label}, "HostConfig": map[string]string{"NetworkMode": c.network}})
		}
		_ = json.MarshalWrite(w, all)
	case r.URL.Path == "/images/create":
		body, _ := io.ReadAll(r.Body)
		d.pullBody = string(body)
		r.Body = io.NopCloser(strings.NewReader(d.pullBody))
		d.pulled = r.FormValue("fromImage")
	case r.URL.Path == "/info":
		_ = json.MarshalWrite(w, map[string]any{"Runtimes": map[string]any{"runsc": map[string]any{}}, "OSType": "linux",
			"Architecture": "x86_64", "Name": "host-1", "DockerRootDir": "/var/lib/docker"})
	case r.URL.Path == "/containers/create":
		d.created = nil
		_ = json.UnmarshalRead(r.Body, &d.created)
		d.containers++
		w.WriteHeader(http.StatusCreated)
	case strings.HasSuffix(r.URL.Path, "/json") && strings.HasPrefix(r.URL.Path, "/containers/"):
		c, ok := containers[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/containers/"), "/json")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.MarshalWrite(w, map[string]any{
			"Config":     map[string]any{"Image": c.image, "Labels": map[string]string{serverLabel: c.label}},
			"HostConfig": map[string]string{"NetworkMode": c.network, "Runtime": c.runtime},
		})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func newProxy(t *testing.T) (*Proxy, *docker) {
	t.Helper()
	// A unix socket's path is short; t.TempDir's is too long on macOS.
	dir, err := os.MkdirTemp("", "dp") //nolint:usetesting // see above
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "d.sock")
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	d := &docker{}
	srv := &http.Server{Handler: d, ReadHeaderTimeout: 0}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	p := New(Config{
		Socket: socket, Runtime: "runsc", Images: []string{execd, pythonID},
		Clients:   map[netip.Addr]string{netip.MustParseAddr("10.213.11.10"): network},
		MaxMemory: 8 << 30, MaxNanoCPUs: 4e9, MaxPids: 256, MaxStorage: 10 << 30,
	}, slog.New(slog.DiscardHandler))
	return p, d
}

func (p *Proxy) do(t *testing.T, from, method, path, body string) (int, string) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	r.RemoteAddr = from
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	out, _ := io.ReadAll(w.Body)
	return w.Code, string(out)
}

// sandbox is a create as OpenSandbox sends it.
const sandbox = `{"Image":"python@sha256:2","Cmd":["tail","-f","/dev/null"],"Labels":{"opensandbox.io/id":"x"},
"HostConfig":{"NetworkMode":"aiyori-sandboxes-1","Runtime":"runsc","SecurityOpt":["no-new-privileges=true"],
"CapDrop":["NET_RAW"],"PidsLimit":256,"Memory":268435456,"NanoCpus":500000000,"Privileged":false,"Binds":null,
"PortBindings":{"44772/tcp":[{"HostIp":"127.0.0.1","HostPort":"40001"}]}}}`

// helper is OpenSandbox's helper of execd, which names no limits.
const helper = `{"Image":"opensandbox/execd@sha256:1","Cmd":["tail","-f","/dev/null"],
"HostConfig":{"NetworkMode":"aiyori-sandboxes-1","Runtime":"runsc"}}`

// A server runs sandboxes of the allowed images on its own network with
// gVisor, within the capacity; the proxy stamps them as the server's and
// gives a container without limits the least. A create that reaches
// further is refused before Docker sees it.
func TestACreateStaysOnTheServersNetwork(t *testing.T) {
	p, d := newProxy(t)
	if code, out := p.do(t, server, http.MethodPost, "/v1.47/containers/create", sandbox); code != http.StatusCreated {
		t.Fatalf("the sandbox's create: %d %s", code, out)
	}
	if host, _ := d.created["HostConfig"].(map[string]any); host["MemorySwap"] != host["Memory"] {
		t.Errorf("swap %v beside memory %v", host["MemorySwap"], host["Memory"])
	}
	if labels, _ := d.created["Labels"].(map[string]any); labels[serverLabel] != network || labels["opensandbox.io/id"] != "x" {
		t.Errorf("labels %v", d.created["Labels"])
	}
	d.containers = 0
	if code, out := p.do(t, server, http.MethodPost, "/containers/create", helper); code != http.StatusCreated {
		t.Fatalf("the helper's create: %d %s", code, out)
	}
	host, _ := d.created["HostConfig"].(map[string]any)
	if host["Memory"] != float64(minMemory) || host["MemorySwap"] != float64(minMemory) || host["PidsLimit"] != float64(minPids) ||
		!reflect.DeepEqual(host["StorageOpt"], map[string]any{"size": strconv.Itoa(10 << 30)}) {
		t.Errorf("the helper's limits %v", host)
	}
	reached := len(d.reached)
	for name, body := range refusedCreates {
		if code, _ := p.do(t, server, http.MethodPost, "/containers/create", body); code != http.StatusForbidden {
			t.Errorf("%s: %d", name, code)
		}
	}
	d.containers = maxContainers
	if code, _ := p.do(t, server, http.MethodPost, "/containers/create", sandbox); code != http.StatusForbidden {
		t.Errorf("a third container: %d", code)
	}
	for _, r := range d.reached[reached:] {
		if r == "POST /containers/create" {
			t.Errorf("Docker saw a refused create")
		}
	}
}

// refusedCreates are creates Docker, which reads names in any case and
// takes the last of a name, would run with more than a sandbox's rights.
var refusedCreates = map[string]string{
	"privileged":        strings.Replace(sandbox, `"Privileged":false`, `"Privileged":true`, 1),
	"in other case":     strings.Replace(sandbox, `"Privileged":false`, `"privileged":true`, 1),
	"a host mount":      strings.Replace(sandbox, `"Binds":null`, `"Binds":["/:/host"]`, 1),
	"unmasked":          strings.Replace(sandbox, `"Binds":null`, `"MaskedPaths":[]`, 1),
	"unmasked in case":  strings.Replace(sandbox, `"Binds":null`, `"maskedpaths":[]`, 1),
	"writable proc":     strings.Replace(sandbox, `"Binds":null`, `"readonlypaths":[]`, 1),
	"a capability":      strings.Replace(sandbox, `"Binds":null`, `"CapAdd":["SYS_ADMIN"]`, 1),
	"another net":       strings.Replace(sandbox, `"NetworkMode":"aiyori-sandboxes-1"`, `"NetworkMode":"host"`, 1),
	"a second net mode": strings.Replace(sandbox, `"Binds":null`, `"networkmode":"host"`, 1),
	"runc":              strings.Replace(sandbox, `"Runtime":"runsc"`, `"Runtime":"runc"`, 1),
	"another image":     strings.Replace(sandbox, `python@sha256:2`, `alpine`, 1),
	"a second image":    strings.Replace(sandbox, `"Cmd"`, `"image":"alpine","Cmd"`, 1),
	"unconfined":        strings.Replace(sandbox, `"no-new-privileges=true"`, `"seccomp=unconfined"`, 1),
	"a public port":     strings.Replace(sandbox, `"127.0.0.1"`, `"0.0.0.0"`, 1),
	"a port in case":    strings.Replace(sandbox, `"HostIp":"127.0.0.1"`, `"HostIp":"127.0.0.1","HOSTIP":"0.0.0.0"`, 1),
	"host pids":         strings.Replace(sandbox, `"Binds":null`, `"PidMode":"host"`, 1),
	"an endpoint":       strings.Replace(sandbox, `"Labels"`, `"NetworkingConfig":{"EndpointsConfig":{"aiyori_db":{}}},"Labels"`, 1),
	"endpoint settings": strings.Replace(sandbox, `"Labels"`,
		`"NetworkingConfig":{"EndpointsConfig":{"aiyori-sandboxes-1":{"DriverOpts":{"com.docker.network.endpoint.sysctls":"x"}}}},"Labels"`, 1),
	"an endpoint alias":  strings.Replace(sandbox, `"Labels"`, `"NetworkingConfig":{"EndpointsConfig":{"aiyori-sandboxes-1":{"Aliases":["api"]}}},"Labels"`, 1),
	"two spellings":      strings.Replace(sandbox, `"Labels"`, `"hostconfig":{"Privileged":true},"Labels"`, 1),
	"the proxy's label":  strings.Replace(sandbox, `"opensandbox.io/id":"x"`, `"Aiyori.Sandbox.Server":"aiyori-sandboxes-2"`, 1),
	"no memory bound":    strings.Replace(sandbox, `"Memory":268435456`, `"Memory":0`, 1),
	"too much memory":    strings.Replace(sandbox, `"Memory":268435456`, `"Memory":9663676416`, 1),
	"too many processes": strings.Replace(sandbox, `"PidsLimit":256`, `"PidsLimit":-1`, 1),
	"too many cores":     strings.Replace(sandbox, `"NanoCpus":500000000`, `"NanoCpus":8000000000`, 1),
	"unbounded swap":     strings.Replace(sandbox, `"Binds":null`, `"MemorySwap":-1`, 1),
	"too much storage":   strings.Replace(sandbox, `"Binds":null`, `"StorageOpt":{"size":"99999999999"}`, 1),
	"storage in units":   strings.Replace(sandbox, `"Binds":null`, `"StorageOpt":{"size":"1T"}`, 1),
	"a storage option":   strings.Replace(sandbox, `"Binds":null`, `"StorageOpt":{"dm.basesize":"1"}`, 1),
	"not json at all":    "{",
}

// A server reaches only the containers the proxy made for it, through
// the calls OpenSandbox makes; exec, volumes, another server's sandbox,
// an unstamped or foreign container, Aiyori's containers, an unplain
// path and unknown clients are refused.
func TestAServerReachesOnlyItsSandboxes(t *testing.T) {
	p, _ := newProxy(t)
	for _, allowed := range []struct{ method, path string }{
		{http.MethodGet, "/_ping"}, {http.MethodGet, "/v1.47/containers/mine/json"}, {http.MethodPost, "/containers/mine/start"},
		{http.MethodPut, "/containers/mine/archive"}, {http.MethodGet, "/containers/mine/archive"}, {http.MethodDelete, "/containers/mine"},
		{http.MethodPost, "/images/create?fromImage=python&tag=sha256:2"}, {http.MethodGet, "/networks/" + network},
	} {
		if code, out := p.do(t, server, allowed.method, allowed.path, ""); code == http.StatusForbidden {
			t.Errorf("%s %s refused: %s", allowed.method, allowed.path, out)
		}
	}
	for _, refused := range []struct{ from, method, path string }{
		{server, http.MethodPost, "/containers/mine/exec"}, {server, http.MethodPost, "/exec/abc/start"},
		{server, http.MethodGet, "/volumes"}, {server, http.MethodPost, "/volumes/create"},
		{server, http.MethodDelete, "/containers/theirs"}, {server, http.MethodPut, "/containers/aiyori-api-1/archive"},
		{server, http.MethodDelete, "/containers/unstamped"}, {server, http.MethodPost, "/containers/runc/start"},
		{server, http.MethodPut, "/containers/foreign/archive"},
		{server, http.MethodPost, "/images/create?fromImage=alpine"}, {server, http.MethodGet, "/networks/aiyori_db"},
		{server, http.MethodPost, "/containers/mine/update"}, {"10.213.11.99:1", http.MethodGet, "/_ping"},
		{server, http.MethodGet, "/containers/mine/../aiyori-api-1/json"}, {server, http.MethodGet, "/containers/mine%2Fjson"},
		{server, http.MethodGet, "/containers/json/"},
	} {
		if code, _ := p.do(t, refused.from, refused.method, refused.path, ""); code != http.StatusForbidden {
			t.Errorf("%s %s from %s: %d", refused.method, refused.path, refused.from, code)
		}
	}
	code, out := p.do(t, server, http.MethodGet, "/containers/json?all=1", "")
	if code != http.StatusOK || !strings.Contains(out, `"mine"`) || strings.Contains(out, "theirs") || strings.Contains(out, "unstamped") {
		t.Errorf("list: %d %s", code, out)
	}
}

// Creates at once still leave a server at most its two containers: one
// create per network counts and runs at a time.
func TestConcurrentCreatesKeepTheCap(t *testing.T) {
	p, d := newProxy(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	created := 0
	for range 50 {
		wg.Go(func() {
			if code, _ := p.do(t, server, http.MethodPost, "/containers/create", sandbox); code == http.StatusCreated {
				mu.Lock()
				created++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if created != maxContainers || d.containers != maxContainers {
		t.Errorf("%d creates passed, Docker has %d containers", created, d.containers)
	}
}

// Names fold as strings.EqualFold does, Kelvin sign and long s too, and
// a body cannot hold so many names that checking them takes long.
func TestNamesAreCheckedInLinearTime(t *testing.T) {
	for _, pair := range [][2]string{{"Kind", "Kind"}, {"Pids", "Pidſ"}, {"HostIp", "HOSTIP"}} {
		if fold(pair[0]) != fold(pair[1]) || !strings.EqualFold(pair[0], pair[1]) {
			t.Errorf("%q and %q fold apart", pair[0], pair[1])
		}
	}
	if fold("HostIp") == fold("HostIq") {
		t.Error("different names fold alike")
	}
	wide := map[string]any{}
	for i := range maxKeysPerObject + 1 {
		wide[strconv.Itoa(i)] = true
	}
	if err := unambiguous(wide); err == nil {
		t.Error("an object with too many names passed")
	}
	var deep []any
	for range maxKeys/maxKeysPerObject + 1 {
		obj := map[string]any{}
		for i := range maxKeysPerObject {
			obj[strconv.Itoa(i)] = true
		}
		deep = append(deep, obj)
	}
	if err := unambiguous(map[string]any{"Labels": deep}); err == nil {
		t.Error("a body with too many names passed")
	}
	if err := unambiguous(map[string]any{"HostConfig": map[string]any{"Memory": 1.0, "Key": 1.0, "key": 2.0}}); err == nil {
		t.Error("names that fold alike passed")
	}
}

// Docker reads a form in the body before the query the proxy checked,
// so only a create and a copy into a container carry a body: a pull's
// form, plain or chunked, never reaches Docker.
func TestOnlyACreateOrACopyCarriesABody(t *testing.T) {
	p, d := newProxy(t)
	for _, chunked := range []bool{false, true} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/images/create?fromImage=python&tag=sha256:2",
			strings.NewReader("fromImage=alpine&fromSrc=-"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if chunked {
			r.ContentLength, r.TransferEncoding = -1, []string{"chunked"}
		}
		r.RemoteAddr = server
		p.ServeHTTP(httptest.NewRecorder(), r)
		if d.pulled != "python" || d.pullBody != "" {
			t.Errorf("chunked %v: Docker pulled %q with body %q", chunked, d.pulled, d.pullBody)
		}
	}
}

// OpenSandbox checks gVisor in the daemon's info at its start; the
// servers see the runtimes and platform, not the host's paths or name.
func TestInfoTellsOnlyRuntimesAndPlatform(t *testing.T) {
	p, _ := newProxy(t)
	code, out := p.do(t, server, http.MethodGet, "/v1.47/info", "")
	if code != http.StatusOK || !strings.Contains(out, "runsc") || strings.Contains(out, "host-1") || strings.Contains(out, "/var/lib") {
		t.Errorf("info: %d %s", code, out)
	}
}
