// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package opensandbox

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// server fakes the OpenSandbox server and one sandbox's execd on one
// listener: the lifecycle API under /v1, execd behind the server's proxy
// route.
type server struct {
	mu      sync.Mutex
	t       *testing.T
	srv     *httptest.Server
	events  []string
	created map[string]any
	command map[string]any // the last
	ran     []map[string]any
	files   []string
	// downloads are the files the command wrote, by path.
	downloads map[string][]byte
	deleted   []string
	token     string
	// leftovers are earlier sandboxes on the Docker host, by id, with the
	// server each belongs to.
	leftovers map[string]string
}

func newServer(t *testing.T, events ...string) *server {
	t.Helper()
	s := &server{t: t, events: events}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	const proxied = "/v1/sandboxes/sbx-1/proxy/44772/"
	if path, ok := strings.CutPrefix(r.URL.Path, proxied); ok {
		r.URL.Path = "/execd/" + path
	} else if strings.HasPrefix(r.URL.Path, "/v1/") {
		s.lifecycle(w, r)
		return
	}
	if r.Header.Get("X-EXECD-ACCESS-TOKEN") != s.token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/execd/ping":
	case "/execd/files/download":
		content, ok := s.downloads[r.URL.Query().Get("path")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(content)
	case "/execd/files/upload":
		reader, err := r.MultipartReader()
		if err != nil {
			s.t.Error(err)
			return
		}
		for part, err := reader.NextPart(); err == nil; part, err = reader.NextPart() {
			body, _ := io.ReadAll(part)
			// execd takes metadata and content as file parts only.
			if part.FileName() == "" {
				s.t.Errorf("%s is not a file part", part.FormName())
			}
			if part.FormName() == "metadata" {
				s.files = append(s.files, string(body))
			}
		}
	case "/execd/command":
		s.command = nil
		_ = json.UnmarshalRead(r.Body, &s.command)
		s.ran = append(s.ran, s.command)
		for _, e := range s.events {
			_, _ = fmt.Fprintf(w, "%s\n\n", e)
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *server) lifecycle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("OPEN-SANDBOX-API-KEY") != "the-key" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes":
		_ = json.UnmarshalRead(r.Body, &s.created)
		env, _ := s.created["env"].(map[string]any)
		s.token, _ = env["EXECD_ACCESS_TOKEN"].(string)
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"id":"sbx-1","status":{"state":"Running"}}`)
	case r.Method == http.MethodGet && r.URL.Path == "/v1/sandboxes":
		var items []map[string]string
		for id, server := range s.leftovers {
			if r.URL.Query().Get("metadata") == "aiyori-server="+server {
				items = append(items, map[string]string{"id": id})
			}
		}
		_ = json.MarshalWrite(w, map[string]any{"items": items})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/sandboxes/"):
		s.deleted = append(s.deleted, strings.TrimPrefix(r.URL.Path, "/v1/sandboxes/"))
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *server) client(t *testing.T) *Client {
	t.Helper()
	c, err := New(Config{URL: s.srv.URL, Name: "offline-1", APIKey: "the-key", Image: "python@sha256:abc", Poll: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var spec = sandbox.SandboxSpec{
	RunID:     uuid.NewV7(),
	Files:     []runs.SandboxFile{{Path: "SKILL.md", Content: []byte("x")}, {Path: "scripts/run.py", Content: []byte("y"), Script: true}},
	Command:   []string{"python3", "scripts/run.py", "a"},
	Network:   "offline",
	Resources: runs.Resources{CPUMillis: 500, MemoryMiB: 256, Timeout: 30 * time.Second},
}

func TestARunGetsItsOwnSandboxAndRemovesIt(t *testing.T) {
	s := newServer(t, `{"type":"stdout","text":"hello "}`, `data: {"type":"stderr","text":"world"}`, `{"type":"execution_complete","exit_code":0}`)
	res, err := s.client(t).Run(t.Context(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "hello world" || res.ExitCode != 0 || res.TimedOut {
		t.Errorf("result %+v", res)
	}
	limits, _ := s.created["resourceLimits"].(map[string]any)
	if limits["cpu"] != "500m" || limits["memory"] != "256Mi" || s.created["timeout"] != float64(150) || len(s.token) != 64 {
		t.Errorf("created %+v", s.created)
	}
	if s.command["uid"] != float64(nobody) || s.command["timeout"] != float64(30000) || s.command["cwd"] != workdir {
		t.Errorf("command %+v", s.command)
	}
	// execd hands its environment to the command: the script does not
	// see the sandbox's token.
	if env, ok := s.command["envs"].(map[string]any); !ok || env["EXECD_ACCESS_TOKEN"] != "" {
		t.Errorf("the script's environment %+v", s.command["envs"])
	}
	if len(s.files) != 2 || !strings.Contains(s.files[1], `"mode":755`) || !strings.Contains(s.files[1], "/workspace/skill/scripts/run.py") {
		t.Errorf("files %v", s.files)
	}
	if !slices.Equal(s.deleted, []string{"sbx-1"}) || s.created["metadata"].(map[string]any)["aiyori-server"] != "offline-1" {
		t.Errorf("deleted %v, metadata %v", s.deleted, s.created["metadata"])
	}
}

func TestACommandKilledAtItsLimitTimedOut(t *testing.T) {
	s := newServer(t, `{"type":"error","error":{"ename":"CommandExecError","exit_code":-1}}`)
	short := spec
	short.Resources.Timeout = 0
	res, err := s.client(t).Run(t.Context(), short)
	if err != nil || !res.TimedOut || res.ExitCode != -1 {
		t.Errorf("result %+v, %v", res, err)
	}
}

func TestTheConfigurationIsComplete(t *testing.T) {
	for _, c := range []Config{
		{URL: "ftp://x", Name: "n", APIKey: "k", Image: "i"},
		{URL: "http://x", APIKey: "k", Image: "i"},
		{URL: "http://x", Name: "n", Image: "i"},
		{URL: "http://x", Name: "n", APIKey: "k"},
		{URL: "http://x", Name: "n", APIKey: "k", Image: "i", Proxy: "socks5://p:1080"},
	} {
		if _, err := New(c); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
}

// A script runs on the server of its network admission chose, and one
// whose network or server there is none of is refused before any
// sandbox exists.
func TestAScriptRunsOnlyOnItsServer(t *testing.T) {
	s := newServer(t, `{"type":"execution_complete","exit_code":0}`)
	servers := Servers{"offline": {s.client(t)}}
	if _, err := servers.Run(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	internet, second := spec, spec
	internet.Network, second.Slot = "internet", 1
	for _, refused := range []sandbox.SandboxSpec{internet, second} {
		s.created = nil
		if _, err := servers.Run(t.Context(), refused); err == nil || s.created != nil {
			t.Errorf("%s %d ran on offline 0: %v", refused.Network, refused.Slot, err)
		}
	}
	if got := servers.Count(); !maps.Equal(got, map[string]int{"offline": 1}) {
		t.Errorf("servers %v", got)
	}
}

// Before a sandbox starts, its server removes what it still has of
// earlier runs, so the new one has its network to itself; another
// server's sandboxes on the same Docker host stay.
func TestAServerRemovesItsLeftoversFirst(t *testing.T) {
	s := newServer(t, `{"type":"execution_complete","exit_code":0}`)
	s.leftovers = map[string]string{"old-1": "offline-1", "theirs": "offline-2"}
	if _, err := s.client(t).Run(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.deleted, []string{"old-1", "sbx-1"}) {
		t.Errorf("deleted %v", s.deleted)
	}
}

// An internet server's script gets its proxy as the only way out and the
// run's own values in its command alone, never the container's; they
// cannot replace the proxy, and no script sees execd's token.
func TestAnInternetScriptGetsItsProxyAndItsRunsValues(t *testing.T) {
	s := newServer(t, `{"type":"execution_complete","exit_code":0}`)
	c, err := New(Config{
		URL: s.srv.URL, Name: "offline-1", APIKey: "the-key", Image: "python@sha256:abc", Poll: time.Millisecond, Proxy: "http://10.213.8.2:3128",
	})
	if err != nil {
		t.Fatal(err)
	}
	with := spec
	with.Env = map[string]string{"AIYORI_API_KEY": "aiyori_a_b", "HTTPS_PROXY": "http://elsewhere:1"}
	with.ProxyAuth = "run:the-credential"
	if _, err := c.Run(t.Context(), with); err != nil {
		t.Fatal(err)
	}
	env, _ := s.command["envs"].(map[string]any)
	if created, _ := s.created["env"].(map[string]any); created["AIYORI_API_KEY"] != nil {
		t.Errorf("the container's environment %+v carries the run's key", created)
	}
	proxy := "http://run:the-credential@10.213.8.2:3128"
	if env["AIYORI_API_KEY"] != "aiyori_a_b" || env["HTTPS_PROXY"] != proxy || env["http_proxy"] != proxy || env["EXECD_ACCESS_TOKEN"] != "" {
		t.Errorf("the script's environment %+v", env)
	}
	if offline := s.client(t); offline.env()["HTTPS_PROXY"] != "" {
		t.Error("an offline script has a proxy")
	}
}

// Input files go to /workspace/input, readable and not executable.
func TestInputFilesGoToTheirOwnFolder(t *testing.T) {
	s := newServer(t, `{"type":"execution_complete","exit_code":0}`)
	with := spec
	with.Inputs = []runs.SandboxFile{{Path: "rows.csv", Content: []byte("a,b")}}
	if _, err := s.client(t).Run(t.Context(), with); err != nil {
		t.Fatal(err)
	}
	if len(s.files) != 3 || !strings.Contains(s.files[2], `"/workspace/input/rows.csv"`) || !strings.Contains(s.files[2], `"mode":644`) {
		t.Errorf("files %v", s.files)
	}
}

// A result file the command did not write, or one over the bound, is
// left out; the run itself ends as the command did.
func TestAResultFileMissingOrTooLargeIsLeftOut(t *testing.T) {
	s := newServer(t, `{"type":"execution_complete","exit_code":0}`)
	s.downloads = map[string][]byte{"/tmp/output/a.csv": []byte("a,b\n"), "/tmp/output/big.bin": make([]byte, maxCollected+1)}
	collecting := spec
	collecting.Collect = []string{"/tmp/output/a.csv", "/tmp/output/big.bin", "/tmp/output/none.txt"}
	res, err := s.client(t).Run(t.Context(), collecting)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 1 || res.Files[0].Path != "/tmp/output/a.csv" || string(res.Files[0].Content) != "a,b\n" || res.ExitCode != 0 {
		t.Errorf("files %+v, exit %d", res.Files, res.ExitCode)
	}
}
