// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package opensandbox runs a skill's script in an OpenSandbox sandbox
// (github.com/opensandbox-group/OpenSandbox, release 1.3.0; docs/explanation/agent-tools.md): it
// implements assistant.Sandbox on the lifecycle API of the OpenSandbox
// server and the execd API inside each sandbox, which the server proxies
// to on the sandbox's internal network. A server runs one sandbox at a
// time, which has its network to itself (docs/explanation/agent-tools.md); every sandbox gets an
// execd token of its own and is removed after its one command.
package opensandbox

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// execdPort is where execd listens in every sandbox.
const execdPort = 44772

// serverKey is the metadata key of the server a sandbox belongs to.
const serverKey = "aiyori-server"

// tokenEnv carries a sandbox's execd token into its container.
const tokenEnv = "EXECD_ACCESS_TOKEN"

// workdir is the folder in the sandbox that holds the skill's files and
// where its script runs.
const workdir = "/workspace/skill"

// inputdir holds the run's input files, which the script reads.
const inputdir = "/workspace/input"

// nobody runs the script: execd itself is root in a Compose sandbox and
// nobody in a Kubernetes one, where it then runs the script as itself.
const nobody = 65534

// minLifetime is the shortest lifetime OpenSandbox gives a sandbox; it
// removes one that outlives its run by then on its own.
const minLifetime = 60 * time.Second

// callTimeout bounds one request to the server or to execd, so a server
// that stops answering cannot hold a run past its sandbox: the longest
// is a command's output, which streams for the script's limit after its
// setup.
var callTimeout = runs.MaxResources.Timeout + sandbox.SandboxSetup + time.Minute

// Config is where the OpenSandbox server is and what sandboxes run.
type Config struct {
	// URL is the server's lifecycle API, such as http://opensandbox:8080.
	URL string
	// Name tells this server's sandboxes from others on the Docker host,
	// such as offline-1.
	Name string
	// APIKey authenticates to the server.
	APIKey string
	// Image is the sandboxes' image, pinned by digest.
	Image string
	// Proxy, when set, is the only way out of the server's sandboxes, an
	// http URL a script's HTTP_PROXY and HTTPS_PROXY name: the internet
	// server's (docs/explanation/agent-tools.md). The offline server's sandboxes have none.
	Proxy string
	// Poll is how often execd is asked whether it is ready; 200ms when 0.
	Poll time.Duration
	// HTTP is the client; one without a proxy when nil.
	HTTP *http.Client
}

// Client implements assistant.Sandbox.
type Client struct {
	base  *url.URL
	cfg   Config
	http  *http.Client
	token func() (string, error)
}

var _ sandbox.Sandbox = (*Client)(nil)

// New returns a client of the server at cfg.URL.
func New(cfg Config) (*Client, error) {
	base, err := url.Parse(cfg.URL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, fmt.Errorf("opensandbox: the server URL %q is not http(s)://host", cfg.URL)
	}
	if cfg.Name == "" || cfg.APIKey == "" || cfg.Image == "" {
		return nil, errors.New("opensandbox: the name, the API key and the image are required")
	}
	if p, err := url.Parse(cfg.Proxy); cfg.Proxy != "" && (err != nil || p.Scheme != "http" || p.Host == "") {
		return nil, fmt.Errorf("opensandbox: the proxy %q is not http://host:port", cfg.Proxy)
	}
	if cfg.Poll <= 0 {
		cfg.Poll = 200 * time.Millisecond
	}
	client := cfg.HTTP
	if client == nil {
		// Never a proxy from the environment: every address is internal.
		client = &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: callTimeout}
	}
	return &Client{base: base, cfg: cfg, http: client, token: randomToken}, nil
}

// Run implements assistant.Sandbox: a new sandbox with the spec's CPU and
// memory, the skill's files under /workspace/skill, one command as
// nobody, stopped at its time limit; the sandbox is removed after it.
func (c *Client) Run(ctx context.Context, s sandbox.SandboxSpec) (sandbox.SandboxResult, error) {
	token, err := c.token()
	if err != nil {
		return sandbox.SandboxResult{}, err
	}
	if err := c.clear(ctx); err != nil {
		return sandbox.SandboxResult{}, err
	}
	id, err := c.create(ctx, s, token)
	if err != nil {
		return sandbox.SandboxResult{}, err
	}
	defer c.remove(context.WithoutCancel(ctx), id)
	// The server proxies to execd on the sandbox's internal network,
	// where no port is published (docs/explanation/agent-tools.md).
	at := c.base.JoinPath("v1", "sandboxes", url.PathEscape(id), "proxy", strconv.Itoa(execdPort)) //nolint:gosec // the ID is escaped, the port a number
	e := &execd{client: c.http, base: at, token: token, poll: c.cfg.Poll, env: c.env()}
	if err := e.ready(ctx); err != nil {
		return sandbox.SandboxResult{}, err
	}
	if len(s.Files) > 0 {
		if err := e.upload(ctx, workdir, s.Files); err != nil {
			return sandbox.SandboxResult{}, err
		}
	}
	if len(s.Inputs) > 0 {
		if err := e.upload(ctx, inputdir, s.Inputs); err != nil {
			return sandbox.SandboxResult{}, err
		}
	}
	res, err := e.command(ctx, s)
	if err != nil {
		return res, err
	}
	res.Files, err = e.collect(ctx, s.Collect, s.CollectLimit)
	return res, err
}

// create starts a sandbox that idles until its command, with execd's
// token as its only environment value.
func (c *Client) create(ctx context.Context, s sandbox.SandboxSpec, token string) (string, error) {
	lifetime := max(s.Resources.Timeout+sandbox.SandboxSetup, minLifetime)
	body := map[string]any{
		"image":      map[string]any{"uri": cmp.Or(s.Image, c.cfg.Image)},
		"entrypoint": []string{"tail", "-f", "/dev/null"},
		"timeout":    int(math.Ceil(lifetime.Seconds())),
		"resourceLimits": map[string]string{
			"cpu": strconv.Itoa(s.Resources.CPUMillis) + "m", "memory": strconv.Itoa(s.Resources.MemoryMiB) + "Mi",
		},
		"env":      map[string]string{tokenEnv: token},
		"metadata": map[string]string{"aiyori-run": s.RunID.String(), serverKey: c.cfg.Name},
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := c.lifecycle(ctx, http.MethodPost, "sandboxes", body, &out); err != nil {
		return "", fmt.Errorf("create sandbox: %w", err)
	}
	if out.ID == "" {
		return "", errors.New("create sandbox: no id")
	}
	return out.ID, nil
}

// env is the environment of a script: execd's token blanked, since
// execd 1.3.0 hands its own environment to a command, and the proxy.
func (c *Client) env() map[string]string {
	env := map[string]string{tokenEnv: ""}
	if c.cfg.Proxy != "" {
		for _, name := range proxyNames {
			env[name] = c.cfg.Proxy
		}
	}
	return env
}

// clear removes the sandboxes this server still has of earlier runs, whose
// removal failed or whose job stopped: admission gives a server one run
// at a time, so each is a leftover, and no sandbox may share its network
// with another (docs/explanation/agent-tools.md). A failure fails the run before it starts.
func (c *Client) clear(ctx context.Context) error {
	var out struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	query := url.Values{"metadata": {serverKey + "=" + c.cfg.Name}, "pageSize": {"200"}}
	if err := c.call(ctx, http.MethodGet, c.base.JoinPath("v1", "sandboxes"), query, nil, &out); err != nil {
		return fmt.Errorf("list leftover sandboxes: %w", err)
	}
	for _, s := range out.Items {
		if err := c.lifecycle(ctx, http.MethodDelete, "sandboxes/"+url.PathEscape(s.ID), nil, nil); err != nil {
			return fmt.Errorf("remove leftover sandbox: %w", err)
		}
	}
	return nil
}

// remove deletes the sandbox; a failure leaves it to its lifetime.
func (c *Client) remove(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_ = c.lifecycle(ctx, http.MethodDelete, "sandboxes/"+url.PathEscape(id), nil, nil)
}

// lifecycle calls the server's API under /v1 with the API key.
func (c *Client) lifecycle(ctx context.Context, method, path string, in, out any) error {
	return c.call(ctx, method, c.base.JoinPath("v1", path), nil, in, out) //nolint:gosec // callers pass constant paths with escaped IDs
}

// call calls the server at u with query and the API key.
func (c *Client) call(ctx context.Context, method string, u *url.URL, query url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		encoded, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	if query != nil {
		u.RawQuery = query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return err
	}
	req.Header.Set("OPEN-SANDBOX-API-KEY", c.cfg.APIKey)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s: status %d", method, u.Path, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.UnmarshalRead(io.LimitReader(resp.Body, 1<<20), out)
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// proxyNames are the environment values a script's clients take the proxy
// from.
var proxyNames = []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "ALL_PROXY", "all_proxy"}
