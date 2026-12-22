// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// Client calls the routes from the work role with its certificate, on
// the api's internal port (runfiles.Client.Internal).
type Client struct {
	base   *url.URL
	http   *http.Client
	bounds workfiles.Bounds
}

// NewClient returns a client of the api at base; nil without one.
func NewClient(base *url.URL, h *http.Client, bounds workfiles.Bounds) *Client {
	if base == nil {
		return nil
	}
	return &Client{base: base, http: h, bounds: bounds}
}

// List lists the run's workspace.
func (c *Client) List(ctx context.Context, runID uuid.UUID) ([]workfiles.File, error) {
	var out struct {
		Files []listed `json:"files"`
	}
	if err := c.do(ctx, http.MethodGet, c.runURL(runID, "workspace", "files"), nil, nil, &out, 1<<20); err != nil {
		return nil, err
	}
	files := make([]workfiles.File, len(out.Files))
	for i, f := range out.Files {
		files[i] = workfiles.File(f)
	}
	return files, nil
}

// Read reads a file of the run's workspace and the content type the api
// read from its bytes.
func (c *Client) Read(ctx context.Context, runID uuid.UUID, path string) ([]byte, string, error) {
	u := c.runURL(runID, "workspace", "file")
	u.RawQuery = url.Values{"path": {path}}.Encode()
	var out []byte
	header := http.Header{}
	err := c.do(ctx, http.MethodGet, u, nil, header, &out, workfiles.MaxFileBytes)
	return out, header.Get(typeHeader), err
}

// Write creates or replaces a file of the run's workspace.
func (c *Client) Write(ctx context.Context, runID uuid.UUID, path string, content []byte) error {
	u := c.runURL(runID, "workspace", "file")
	u.RawQuery = url.Values{"path": {path}}.Encode()
	return c.do(ctx, http.MethodPut, u, content, nil, nil, 0)
}

// Attach attaches files of the run's workspace to its answer and returns
// their ids; complete is false when one of them could not be.
func (c *Client) Attach(ctx context.Context, runID uuid.UUID, paths []string) ([]uuid.UUID, bool, error) {
	body, err := json.Marshal(map[string]any{"paths": paths})
	if err != nil {
		return nil, false, err
	}
	var out struct {
		IDs      []uuid.UUID `json:"ids"`
		Complete bool        `json:"complete"`
	}
	err = c.do(ctx, http.MethodPost, c.runURL(runID, "workspace", "attach"), body, nil, &out, 64<<10)
	return out.IDs, out.Complete, err
}

// Attachment reads a file of the run's conversation.
func (c *Client) Attachment(ctx context.Context, runID, file uuid.UUID) (workfiles.Attachment, error) {
	var out workfiles.Attachment
	header := http.Header{}
	err := c.do(ctx, http.MethodGet, c.runURL(runID, "attachments", url.PathEscape(file.String())), nil, header, &out.Content, workfiles.MaxFileBytes)
	out.Name, _ = url.PathUnescape(header.Get(nameHeader))
	out.ContentType = header.Get(typeHeader)
	return out, err
}

// Contents are a running command's workspace files (sandbox.Workspaces).
func (c *Client) Contents(ctx context.Context, sandboxRunID uuid.UUID) ([]workfiles.Content, error) {
	var out struct {
		Files []workfiles.Content `json:"files"`
	}
	u := c.base.JoinPath("internal", "assistant-commands", url.PathEscape(sandboxRunID.String()), "workspace")
	err := c.do(ctx, http.MethodGet, u, nil, nil, &out, c.bounds.MaxBytes*4/3+1<<20)
	return out.Files, err
}

// Apply gives the api what a running command changed (sandbox.Workspaces).
func (c *Client) Apply(ctx context.Context, sandboxRunID uuid.UUID, puts []workfiles.Content, removes []string) error {
	if puts == nil {
		puts = []workfiles.Content{}
	}
	if removes == nil {
		removes = []string{}
	}
	body, err := json.Marshal(changes{Put: puts, Remove: removes})
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPut, c.base.JoinPath("internal", "assistant-commands", url.PathEscape(sandboxRunID.String()), "workspace"), body, nil, nil, 0)
}

func (c *Client) runURL(runID uuid.UUID, parts ...string) *url.URL {
	path := append([]string{"internal", "assistant-runs", url.PathEscape(runID.String())}, parts...)
	return c.base.JoinPath(path...) //nolint:gosec // parts are constants and escaped IDs
}

// do sends a request and reads its answer within limit: into out as JSON,
// or as bytes when out is a *[]byte; header, when given, gets the
// answer's headers. A refusal becomes workfiles' error by its problem.
func (c *Client) do(ctx context.Context, method string, u *url.URL, body []byte, header http.Header, out any, limit int64) error {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("workspace: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return problem(resp)
	}
	for k, v := range resp.Header {
		if header != nil {
			header[k] = v
		}
	}
	if out == nil {
		return nil
	}
	content, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("workspace: %w", err)
	}
	if int64(len(content)) > limit {
		return workfiles.ErrFull
	}
	if raw, ok := out.(*[]byte); ok {
		*raw = content
		return nil
	}
	return json.Unmarshal(content, out)
}

// problem is the error of a refused request.
func problem(resp *http.Response) error {
	switch resp.Header.Get(problemHeader) {
	case "path":
		return workfiles.ErrPath
	case "full":
		return workfiles.ErrFull
	case "nofile":
		return workfiles.ErrNoFile
	case "held":
		return workfiles.ErrHeld
	}
	if resp.StatusCode == http.StatusNotFound {
		return assistant.ErrNotFound
	}
	return fmt.Errorf("workspace: status %d", resp.StatusCode)
}
