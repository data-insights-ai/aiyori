// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"mime"
	"net/http"
	"strings"

	kitmcp "github.com/bds421/rho-kit/httpx/v2/mcp"
)

// recorder keeps an operation's answer for the tool result, up to limit
// bytes.
type recorder struct {
	header http.Header
	status int
	Body   bytes.Buffer
	limit  int64
	over   bool
}

func (r *recorder) Header() http.Header { return r.header }

// Code is the status sent, 200 when the handler wrote without one.
func (r *recorder) Code() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *recorder) Write(p []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	if int64(r.Body.Len()+len(p)) > r.limit {
		r.over = true
		return 0, fmt.Errorf("mcp: the answer is over %d bytes", r.limit)
	}
	return r.Body.Write(p)
}

// Result is the answer by its type: JSON as JSON, text as text; anything
// else is a file, whose bytes file returns. A file names itself in
// Content-Disposition.
func (r *recorder) Result() (Result, error) {
	res := Result{Status: r.Code()}
	if r.Body.Len() == 0 {
		return res, nil
	}
	res.ContentType = r.header.Get("Content-Type")
	media, _, err := mime.ParseMediaType(res.ContentType)
	if err != nil {
		media = "application/octet-stream"
	}
	switch {
	case media == "application/json" || strings.HasSuffix(media, "+json"):
		if err := json.Unmarshal(r.Body.Bytes(), &res.Body); err != nil {
			return Result{}, fmt.Errorf("mcp: decode the answer: %w", err)
		}
	case strings.HasPrefix(media, "text/"):
		res.Text = r.Body.String()
	default:
		res.File = true
	}
	if _, params, err := mime.ParseMediaType(r.header.Get("Content-Disposition")); err == nil {
		res.FileName = params["filename"]
	}
	return res, nil
}

// Result is an operation's answer as call_api describes it: the HTTP
// status and what it answered. A refusal is a tool error with this as
// its text, the problem details as body, so an agent reads the detail,
// such as the scope a key lacks.
type Result struct {
	Status int `json:"status"`
	// Body is a JSON answer, or problem details.
	Body any `json:"body,omitempty"`
	// Text is a text answer (a text file, CSV).
	Text string `json:"text,omitempty"`
	// File says any other answer follows as a file: an image, or an
	// embedded resource. A file has its name in FileName.
	File        bool   `json:"file,omitzero"`
	ContentType string `json:"contentType,omitempty"`
	FileName    string `json:"fileName,omitempty"`
}

// Content is a file answer as MCP content: an image as an image, any
// other file as an embedded resource named by uri.
func (r *recorder) Content(res Result, uri string) kitmcp.Content {
	media, _, err := mime.ParseMediaType(res.ContentType)
	if err != nil {
		media = "application/octet-stream"
	}
	if strings.HasPrefix(media, "image/") {
		return kitmcp.Image{Data: r.Body.Bytes(), MIMEType: media}
	}
	return kitmcp.Resource{URI: uri, MIMEType: media, Blob: r.Body.Bytes()}
}
