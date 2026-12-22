// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package runfiles is the api's internal routes of a sandbox run's files and
// keys and the work role's client of them (docs/explanation/agent-tools.md):
// a script's input files and its run's key go out to the work role, a run's
// files come in from it. Only the work role's certificate reaches them
// (the module's Endpoint, x-access internal).
package runfiles

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// inputsPath is the api's internal route that gives the work role a
// running script's input file (docs/explanation/agent-tools.md). Only the work role's
// certificate reaches it; web's, which every browser request carries,
// does not.
const inputsPath = "/internal/sandbox-runs/{run}/inputs/{file}"

// outputsPath is the api's internal route that takes a running sandbox
// run's file (a browser's screenshot, a script's result) from the work
// role and attaches it to the run's answer (docs/explanation/agent-tools.md); only the work role's certificate reaches it.
const outputsPath = "/internal/sandbox-runs/{run}/outputs"

// fileNameHeader carries a run file's name, URL-encoded.
const fileNameHeader = "X-Aiyori-File-Name"

// Files are the services of the internal routes: a script's input files
// out to the work role, runs' keys, and runs' files in from it.
type Files struct {
	Inputs  *sandbox.ScriptInputs
	Keys    *sandbox.ScriptKeys
	Outputs *sandbox.RunOutputs
}

// Patterns are the internal routes, as the module's fragment lists them
// (x-endpoints, x-access internal): the api admits the work role alone.
var Patterns = []string{
	http.MethodGet + " " + inputsPath,
	http.MethodPost + " " + keyPath,
	http.MethodDelete + " " + keyPath,
	http.MethodPost + " " + outputsPath,
}

// Handler answers the internal routes of f.
func Handler(f Files) http.Handler {
	mux := http.NewServeMux()
	for i, h := range []http.Handler{serveInput(f.Inputs), issueKey(f.Keys), deleteKey(f.Keys), takeOutput(f.Outputs)} {
		mux.Handle(Patterns[i], h)
	}
	return mux
}

// serveInput streams an input file the run may read, plaintext; anything
// else is 404, without saying why.
func serveInput(inputs *sandbox.ScriptInputs) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		run, errRun := uuid.Parse(r.PathValue("run"))
		file, errFile := uuid.Parse(r.PathValue("file"))
		if errRun != nil || errFile != nil {
			http.NotFound(w, r)
			return
		}
		att, body, err := inputs.Open(r.Context(), run, file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = body.Close() }()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(att.Size, 10))
		w.Header().Set(fileNameHeader, url.PathEscape(att.Name))
		_, _ = io.Copy(w, io.LimitReader(body, att.Size))
	})
}

// Client calls the api's internal routes over mutual TLS: input
// files (assistant.InputFetcher), runs' keys (assistant.RunKeys) and
// browser screenshots (assistant.OutputSender).
type Client struct {
	base *url.URL
	http *http.Client
}

// Internal is where the api's internal port is and the client that
// reaches it with the work role's certificate, for the other internal
// routes (moduletools); nil without a client.
func (c *Client) Internal() (*url.URL, *http.Client) {
	if c == nil {
		return nil, nil
	}
	return c.base, c.http
}

// NewClient returns a client of the api at base; nil without one.
func NewClient(base string, tlsConfig *tls.Config) (*Client, error) {
	if base == "" {
		return nil, nil //nolint:nilnil // no api: runs with input files fail
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, redact.Safe("SANDBOX_INPUTS_URL is not https://host")
	}
	return &Client{base: u, http: &http.Client{
		Timeout:   2 * time.Minute,
		Transport: &http.Transport{Proxy: nil, TLSClientConfig: tlsConfig, ForceAttemptHTTP2: true},
	}}, nil
}

// Input gets one input file of a running run.
func (c *Client) Input(ctx context.Context, runID, file uuid.UUID) (runs.SandboxFile, error) {
	u := c.base.JoinPath("internal", "sandbox-runs", url.PathEscape(runID.String()), "inputs", url.PathEscape(file.String()))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return runs.SandboxFile{}, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return runs.SandboxFile{}, fmt.Errorf("input %s: %w", file, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return runs.SandboxFile{}, fmt.Errorf("input %s: status %d", file, resp.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(resp.Body, sandbox.MaxInputBytes+1))
	if err != nil {
		return runs.SandboxFile{}, fmt.Errorf("input %s: %w", file, err)
	}
	if len(content) > sandbox.MaxInputBytes {
		return runs.SandboxFile{}, errors.New("input: larger than the bound")
	}
	name, err := url.PathUnescape(resp.Header.Get(fileNameHeader))
	if err != nil {
		name = ""
	}
	return runs.SandboxFile{Path: name, Content: content}, nil
}

// takeOutput attaches a running sandbox run's file to its answer
// and answers its id; a run that is not one, or an answer that closed, is
// 404, without saying why.
func takeOutput(outputs *sandbox.RunOutputs) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		run, err := uuid.Parse(r.PathValue("run"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, sandbox.MaxOutputBytes))
		if err != nil {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
			return
		}
		name, _ := url.PathUnescape(r.Header.Get(fileNameHeader))
		id, err := outputs.Attach(r.Context(), run, cmp.Or(name, "result"), sniff(content), content)
		switch {
		case errors.Is(err, assistant.ErrInvalidInput), errors.Is(err, chat.ErrInvalidInput), errors.Is(err, chat.ErrTooLarge):
			http.Error(w, "not a file within the bounds", http.StatusBadRequest)
			return
		case err != nil:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.MarshalWrite(w, map[string]string{"id": id.String()})
	})
}

// sniffBytes is how much of a file its type is read from.
const sniffBytes = 512

// sniff is a run's file's type as its bytes show it: the sandbox that
// made it is not trusted to name it.
func sniff(content []byte) string {
	return http.DetectContentType(content[:min(len(content), sniffBytes)])
}

// Output gives the api a running sandbox run's file
// (assistant.OutputSender).
func (c *Client) Output(ctx context.Context, runID uuid.UUID, name string, content []byte) (uuid.UUID, error) {
	u := c.base.JoinPath("internal", "sandbox-runs", url.PathEscape(runID.String()), "outputs")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(content))
	if err != nil {
		return uuid.UUID{}, err
	}
	// The api reads the type from the bytes.
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set(fileNameHeader, url.PathEscape(name))
	resp, err := c.http.Do(req)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("output: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		return uuid.UUID{}, fmt.Errorf("output: status %d", resp.StatusCode)
	}
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, 4096), &out); err != nil {
		return uuid.UUID{}, fmt.Errorf("output: %w", err)
	}
	return out.ID, nil
}
