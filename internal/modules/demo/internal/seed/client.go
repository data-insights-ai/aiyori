// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package seed

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// maxAnswer bounds what the seed reads of one answer.
const maxAnswer = 4 << 20

// client calls the public API at base (PUBLIC_URL + /api/v1) as an
// outside agent does.
type client struct {
	http   *http.Client
	origin string
}

// credential is how a call authenticates: an API key, or nothing.
type credential struct {
	token string
}

// call is one request: body is JSON unless raw is set, out gets the JSON
// answer when it is not nil.
type call struct {
	method, path string
	body         any
	raw          []byte
	out          any
	as           credential
}

// do sends c; a status of 400 or more is
// an error naming the operation.
func (cl client) do(ctx context.Context, c call) error {
	var body io.Reader
	contentType := ""
	switch {
	case c.raw != nil:
		body, contentType = bytes.NewReader(c.raw), "application/octet-stream"
	case c.body != nil:
		data, err := json.Marshal(c.body)
		if err != nil {
			return fmt.Errorf("%s %s: %w", c.method, c.path, err)
		}
		body, contentType = bytes.NewReader(data), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, c.method, cl.origin+"/api/v1"+c.path, body)
	if err != nil {
		return fmt.Errorf("%s %s: %w", c.method, c.path, err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.as.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.as.token)
	}
	res, err := cl.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", c.method, c.path, err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return fmt.Errorf("%s %s: %w", c.method, c.path, err)
	}
	if res.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("%s %s: %s: %s", c.method, c.path, res.Status, strings.TrimSpace(string(data)))
	}
	if c.out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, c.out); err != nil {
			return fmt.Errorf("%s %s: answer: %w", c.method, c.path, err)
		}
	}
	return nil
}
