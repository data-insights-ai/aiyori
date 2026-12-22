// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package docker stands between OpenSandbox's servers and the Docker
// API (docs/explanation/agent-tools.md): whoever holds the Docker socket is root on the host, so
// the servers never do. Each server, known by its address, may only run
// sandboxes on its own network with the sandboxes' runtime and images:
// create, start, inspect, stop, remove and copy files into the containers
// on that network, list them, pull the allowed images. Only a create and
// a copy into a container carry a body to Docker. Everything else, a
// privileged container, a host mount, exec, volumes, another container,
// is refused.
package docker

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	pathpkg "path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Config is what the proxy lets through.
type Config struct {
	// Socket is the Docker API's unix socket.
	Socket string
	// Clients maps a server's address to the one Docker network its
	// sandboxes run on.
	Clients map[netip.Addr]string
	// Runtime is the OCI runtime every container runs with, runsc.
	Runtime string
	// Images are the images a container may run and a pull may fetch, by
	// their pinned reference.
	Images []string
	// MaxMemory (bytes), MaxNanoCPUs and MaxPids bound one container.
	MaxMemory   int64
	MaxNanoCPUs int64
	MaxPids     int64
	// MaxStorage (bytes) bounds a container's writable layer through
	// Docker's StorageOpt size, which needs overlay2 on xfs with pquota;
	// 0 sends none and refuses a create that names one.
	MaxStorage int64
}

// Proxy is the Docker API as a server may use it.
type Proxy struct {
	cfg     Config
	forward *httputil.ReverseProxy
	docker  *http.Client
	log     *slog.Logger
	// creating holds one create per network from counting its containers
	// until Docker answered, so two cannot both pass the cap.
	creating map[string]*sync.Mutex
}

// maxCreate bounds a container's create request.
const maxCreate = 1 << 20

// New returns the proxy for cfg.
func New(cfg Config, log *slog.Logger) *Proxy {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", cfg.Socket)
		},
		ResponseHeaderTimeout: 5 * time.Minute,
	}
	target := &url.URL{Scheme: "http", Host: "docker"}
	creating := map[string]*sync.Mutex{}
	for _, network := range cfg.Clients {
		creating[network] = &sync.Mutex{}
	}
	return &Proxy{
		cfg: cfg, log: log, creating: creating, docker: &http.Client{Transport: transport, Timeout: time.Minute},
		forward: &httputil.ReverseProxy{
			Rewrite: func(r *httputil.ProxyRequest) {
				r.SetURL(target)
				r.Out.Host = "docker"
			},
			Transport: transport,
		},
	}
}

// version is the API version prefix a client may put first.
var version = regexp.MustCompile(`^/v[0-9]+\.[0-9]+(/|$)`)

// container is a path on one container: its id or name, then what.
var container = regexp.MustCompile(`^/containers/([A-Za-z0-9][A-Za-z0-9_.-]*)(/[a-z]+)?$`)

// reads are calls that change nothing and name no container; the proxy
// answers /containers/json and /info itself, with less.
var reads = map[string]bool{
	"GET /_ping": true, "HEAD /_ping": true, "GET /version": true, "GET /info": true, "GET /containers/json": true,
}

// imageInspect reads an image by its reference.
var imageInspect = regexp.MustCompile(`^GET /images/.+/json$`)

// containerActions are what a server may do to a container on its
// network, by method.
var containerActions = map[string][]string{
	"":         {http.MethodGet, http.MethodDelete},
	"/json":    {http.MethodGet},
	"/start":   {http.MethodPost},
	"/stop":    {http.MethodPost},
	"/kill":    {http.MethodPost},
	"/wait":    {http.MethodPost},
	"/pause":   {http.MethodPost},
	"/unpause": {http.MethodPost},
	"/archive": {http.MethodGet, http.MethodHead, http.MethodPut},
}

// ServeHTTP lets through what the calling server may do, and refuses
// the rest with 403.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	network, ok := p.network(r)
	if !ok {
		p.refuse(w, r, "unknown client")
		return
	}
	path := r.URL.Path
	// One spelling of a path: what the proxy checks is what Docker routes.
	if pathpkg.Clean(path) != path || strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2f") {
		p.refuse(w, r, "the path is not plain")
		return
	}
	if loc := version.FindStringIndex(path); loc != nil {
		path = "/" + path[loc[1]:]
	}
	if !carriesBody(r.Method, path) {
		withoutBody(r)
	}
	if r.Method == http.MethodPost && path == "/containers/create" {
		lock := p.creating[network]
		lock.Lock()
		defer lock.Unlock()
	}
	if err := p.allow(r, network, path); err != nil {
		p.refuse(w, r, err.Error())
		return
	}
	if r.Method == http.MethodGet && path == "/containers/json" {
		p.list(w, r, network)
		return
	}
	if r.Method == http.MethodGet && path == "/info" {
		p.info(w, r)
		return
	}
	p.forward.ServeHTTP(w, r)
}

// carriesBody reports the calls whose body Docker reads as content the
// proxy checked or lets through: a create, which it checks and
// re-encodes, and a copy into a container, a tar of files.
func carriesBody(method, path string) bool {
	m := container.FindStringSubmatch(path)
	return (method == http.MethodPost && path == "/containers/create") ||
		(method == http.MethodPut && m != nil && m[2] == "/archive")
}

// withoutBody drops a request's body: Docker reads a form in the body
// before the query the proxy checked (a pull's fromImage or fromSrc).
func withoutBody(r *http.Request) {
	r.Body = http.NoBody
	r.ContentLength = 0
	r.TransferEncoding = nil
	r.Header.Del("Content-Length")
	r.Header.Del("Content-Type")
	r.Header.Del("Transfer-Encoding")
}

// network is the Docker network of the calling server.
func (p *Proxy) network(r *http.Request) (string, bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return "", false
	}
	network, ok := p.cfg.Clients[ap.Addr().Unmap()]
	return network, ok
}

// allow decides one request of a server whose sandboxes run on network.
func (p *Proxy) allow(r *http.Request, network, path string) error {
	call := r.Method + " " + path
	switch {
	case reads[call], call == "GET /networks/"+network, imageInspect.MatchString(call):
		return nil
	case call == "POST /containers/create":
		return p.create(r, network)
	case call == "POST /images/create":
		return p.pull(r)
	}
	m := container.FindStringSubmatch(path)
	if m == nil || !slices.Contains(containerActions[m[2]], r.Method) {
		return fmt.Errorf("%s %s is not allowed", r.Method, path)
	}
	return p.owned(r.Context(), m[1], network)
}

// pull allows a pull of an allowed image only.
func (p *Proxy) pull(r *http.Request) error {
	q := r.URL.Query()
	ref := q.Get("fromImage")
	if tag := q.Get("tag"); tag != "" {
		sep := ":"
		if strings.HasPrefix(tag, "sha256:") {
			sep = "@"
		}
		ref += sep + tag
	}
	if q.Get("fromSrc") != "" || !slices.Contains(p.cfg.Images, ref) {
		return fmt.Errorf("pull of %q is not allowed", ref)
	}
	return nil
}

// owned allows a container the proxy made for network's server: its
// label, on network, with the sandboxes' runtime and an allowed image.
func (p *Proxy) owned(ctx context.Context, id, network string) error {
	var c struct {
		Config struct {
			Image  string
			Labels map[string]string
		}
		HostConfig struct{ NetworkMode, Runtime string }
	}
	if err := p.get(ctx, "/containers/"+url.PathEscape(id)+"/json", &c); err != nil {
		return err
	}
	if c.Config.Labels[serverLabel] != network || c.HostConfig.NetworkMode != network ||
		runtimeOf(c.HostConfig.Runtime) != p.cfg.Runtime || !slices.Contains(p.cfg.Images, c.Config.Image) {
		return fmt.Errorf("container %s is not a sandbox of %s", id, network)
	}
	return nil
}

// list answers the containers on network alone.
func (p *Proxy) list(w http.ResponseWriter, r *http.Request, network string) {
	var all []map[string]any
	if err := p.get(r.Context(), "/containers/json?"+r.URL.RawQuery, &all); err != nil {
		http.Error(w, "list containers", http.StatusBadGateway)
		return
	}
	mine := []map[string]any{}
	for _, c := range all {
		hc, _ := c["HostConfig"].(map[string]any)
		labels, _ := c["Labels"].(map[string]any)
		if hc != nil && hc["NetworkMode"] == network && labels[serverLabel] == network {
			mine = append(mine, c)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, mine)
}

// infoFields are all OpenSandbox 1.3.1 reads of the daemon's info:
// Runtimes, to check gVisor at its start (runtime_resolver.py) and for a
// snapshot (snapshot_runtime.py, with DefaultRuntime), and OSType and
// Architecture, the platform of its images (container_ops.py). The rest
// (paths, plugins, the host's name, kernel and other containers) the
// servers never see.
var infoFields = []string{"Runtimes", "DefaultRuntime", "OSType", "Architecture"}

// info answers the daemon's info, only infoFields of it.
func (p *Proxy) info(w http.ResponseWriter, r *http.Request) {
	var all map[string]any
	if err := p.get(r.Context(), "/info", &all); err != nil {
		http.Error(w, "info", http.StatusBadGateway)
		return
	}
	some := map[string]any{}
	for _, name := range infoFields {
		if v, ok := all[name]; ok {
			some[name] = v
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, some)
}

// get reads the Docker API at path into out.
func (p *Proxy) get(ctx context.Context, path string, out any) error {
	// Always the Docker socket: the transport dials nothing else.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil) //nolint:gosec // the unix socket only
	if err != nil {
		return err
	}
	resp, err := p.docker.Do(req) //nolint:gosec // the unix socket only
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("docker %s: status %d", path, resp.StatusCode)
	}
	return json.UnmarshalRead(io.LimitReader(resp.Body, 16<<20), out)
}

// refuse answers 403 and logs what was refused, never a body.
func (p *Proxy) refuse(w http.ResponseWriter, r *http.Request, why string) {
	p.log.Warn("docker proxy refused", slog.String("client", r.RemoteAddr), slog.String("method", r.Method),
		slog.String("path", r.URL.Path), slog.String("why", why))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.MarshalWrite(w, map[string]string{"message": "refused by Aiyori's docker proxy: " + why})
}
