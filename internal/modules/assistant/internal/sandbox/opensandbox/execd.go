// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package opensandbox

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// maxCollected bounds a file read back from a sandbox unless its spec
// says otherwise (SandboxSpec.CollectLimit).
const maxCollected = 8 << 20

// maxKept bounds what is kept of a command's output while it streams: its
// end, where results and errors are.
const maxKept = 1 << 20

// execd speaks to one sandbox's execd with its token.
type execd struct {
	client *http.Client
	base   *url.URL
	token  string
	poll   time.Duration
	env    map[string]string
}

// ready waits until execd answers, or ctx ends.
func (e *execd) ready(ctx context.Context) error {
	ticker := time.NewTicker(e.poll)
	defer ticker.Stop()
	for {
		req, err := e.request(ctx, http.MethodGet, "ping", nil)
		if err != nil {
			return err
		}
		if resp, err := e.client.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("execd not ready: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// upload puts the files under dir, readable by the script, scripts
// executable. They belong to execd's user: root on Compose, so the script
// cannot change them; on Kubernetes execd is nobody itself (ADR 0021) and
// may not chown, so they are the script's, in a sandbox removed after the
// run.
func (e *execd) upload(ctx context.Context, dir string, files []runs.SandboxFile) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, f := range files {
		mode := 644
		if f.Script {
			mode = 755
		}
		meta, err := json.Marshal(map[string]any{"path": path.Join(dir, f.Path), "mode": mode})
		if err != nil {
			return err
		}
		// execd 1.3.1 reads the metadata as a file part, like the file.
		if err := writePart(w, "metadata", "metadata.json", "application/json", meta); err != nil {
			return err
		}
		if err := writePart(w, "file", path.Base(f.Path), "application/octet-stream", f.Content); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	req, err := e.request(ctx, http.MethodPost, "files/upload", &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := e.client.Do(req)
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		why, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("upload: status %d: %s", resp.StatusCode, strings.TrimSpace(string(why)))
	}
	return nil
}

func writePart(w *multipart.Writer, name, filename, contentType string, content []byte) error {
	h := textproto.MIMEHeader{}
	disposition := fmt.Sprintf(`form-data; name=%q`, name)
	if filename != "" {
		disposition += fmt.Sprintf(`; filename=%q`, filename)
	}
	h.Set("Content-Disposition", disposition)
	h.Set("Content-Type", contentType)
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = part.Write(content)
	return err
}

// event is what execd streams of a command.
type event struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	ExitCode *int   `json:"exit_code"`
	Error    *struct {
		ExitCode *int `json:"exit_code"`
	} `json:"error"`
}

// command runs the spec's command in workdir as nobody with the
// script's environment and reads its output as it streams; execd stops it
// at its limit, ctx a little after.
func (e *execd) command(ctx context.Context, s sandbox.SandboxSpec) (sandbox.SandboxResult, error) {
	limit := s.Resources.Timeout
	ctx, cancel := context.WithTimeout(ctx, limit+10*time.Second)
	defer cancel()
	// The run's own values go to this command alone, never the container;
	// execd's blanked token and the proxy win over them.
	env := maps.Clone(s.Env)
	if env == nil {
		env = map[string]string{}
	}
	maps.Copy(env, e.env)
	withProxyAuth(env, s.ProxyAuth)
	body, err := json.Marshal(map[string]any{
		"argv": s.Command, "cwd": cmp.Or(s.Dir, workdir), "timeout": limit.Milliseconds(), "uid": nobody, "gid": nobody, "envs": env,
	})
	if err != nil {
		return sandbox.SandboxResult{}, err
	}
	req, err := e.request(ctx, http.MethodPost, "command", bytes.NewReader(body))
	if err != nil {
		return sandbox.SandboxResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	started := time.Now()
	resp, err := e.client.Do(req)
	if err != nil {
		return sandbox.SandboxResult{}, fmt.Errorf("command: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return sandbox.SandboxResult{}, fmt.Errorf("command: status %d", resp.StatusCode)
	}
	res, err := read(resp.Body)
	stopped := time.Since(started) >= limit
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		res.TimedOut = true
		return res, nil
	case err != nil:
		return sandbox.SandboxResult{}, fmt.Errorf("command output: %w", err)
	case res.ExitCode == -1 && stopped:
		// Killed by a signal at its limit.
		res.TimedOut = true
	}
	return res, nil
}

// read collects a command's events: stdout and stderr in order, and the
// exit code of its end.
func read(r io.Reader) (sandbox.SandboxResult, error) {
	var out bytes.Buffer
	var res sandbox.SandboxResult
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "data:"))
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var ev event
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		switch {
		case ev.Type == "stdout", ev.Type == "stderr":
			out.WriteString(ev.Text)
			if out.Len() > maxKept {
				out.Next(out.Len() - maxKept)
			}
		case ev.Error != nil && ev.Error.ExitCode != nil:
			res.ExitCode = *ev.Error.ExitCode
		case ev.ExitCode != nil:
			res.ExitCode = *ev.ExitCode
		}
	}
	res.Output = strings.ToValidUTF8(out.String(), "�")
	return res, scanner.Err()
}

func (e *execd) request(ctx context.Context, method, p string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, e.base.JoinPath(p).String(), body) //nolint:gosec // p is one of this file's constant paths
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-EXECD-ACCESS-TOKEN", e.token)
	return req, nil
}

// collect reads the files at paths the command wrote; a missing one and
// one over maxCollected are left out, as the run's result says.
func (e *execd) collect(ctx context.Context, paths []string, limit int64) ([]runs.SandboxFile, error) {
	if limit <= 0 {
		limit = maxCollected
	}
	var out []runs.SandboxFile
	for _, p := range paths {
		req, err := e.request(ctx, http.MethodGet, "files/download", nil)
		if err != nil {
			return nil, err
		}
		req.URL.RawQuery = url.Values{"path": {p}}.Encode()
		content, found, err := e.download(req, limit)
		if err != nil {
			return nil, fmt.Errorf("collect %s: %w", p, err)
		}
		if found {
			out = append(out, runs.SandboxFile{Path: p, Content: content})
		}
	}
	return out, nil
}

func (e *execd) download(req *http.Request, limit int64) (content []byte, found bool, err error) {
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, false, nil
	case resp.StatusCode != http.StatusOK:
		return nil, false, fmt.Errorf("status %d", resp.StatusCode)
	}
	content, err = io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, false, err
	}
	return content, int64(len(content)) <= limit, nil
}

// withProxyAuth puts a run's proxy credential ("user:password") into the
// proxy URLs of its command, so its clients send it as
// Proxy-Authorization; nothing without one or without a proxy.
func withProxyAuth(env map[string]string, auth string) {
	user, password, ok := strings.Cut(auth, ":")
	if !ok {
		return
	}
	for _, name := range proxyNames {
		u, err := url.Parse(env[name])
		if env[name] == "" || err != nil {
			continue
		}
		u.User = url.UserPassword(user, password)
		env[name] = u.String()
	}
}
