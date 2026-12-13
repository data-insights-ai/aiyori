// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcpdocs

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// listTools is what the MCP endpoint's tools/list answers a key that may
// call every operation of catalog, asked in process, with the operations
// each tool calls. It fails unless the listing has every task tool.
func listTools(ctx context.Context, catalog []httpapi.Tool, tasks httpapi.Tasks) ([]Tool, error) {
	h, err := httpapi.New(catalog, http.NotFoundHandler(), httpapi.Settings{
		Tasks:   tasks,
		Version: "docs", MaxAnswer: 1, MaxFile: 1, MaxCalls: 1, MaxRequest: 1 << 20,
		Allows: func(context.Context, httpapi.Tool) bool { return true },
	})
	if err != nil {
		return nil, err
	}
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, httpapi.Path,
		bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	tools, err := decodeListing(w.Code, w.Body.Bytes())
	if err != nil {
		return nil, err
	}
	return withNeeds(tools, httpapi.ToolNeeds(catalog, tasks))
}

// decodeListing is the tools of a tools/list answer, or why there are none.
func decodeListing(status int, body []byte) ([]Tool, error) {
	if status != http.StatusOK {
		return nil, fmt.Errorf("mcp: tools/list answered %d: %.200s", status, body)
	}
	var out struct {
		Result *struct {
			Tools []Tool `json:"tools"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("mcp: tools/list: %w", err)
	}
	switch {
	case out.Error != nil:
		return nil, fmt.Errorf("mcp: tools/list: error %d: %s", out.Error.Code, out.Error.Message)
	case out.Result == nil || len(out.Result.Tools) == 0:
		return nil, errors.New("mcp: tools/list listed no tools")
	}
	return out.Result.Tools, nil
}

// withNeeds adds each tool's operations and fails on a task tool the
// listing lacks.
func withNeeds(tools []Tool, needs map[string][]string) ([]Tool, error) {
	for i := range tools {
		tools[i].Needs = needs[tools[i].Name]
	}
	var missing []string
	for name := range needs {
		if !slices.ContainsFunc(tools, func(t Tool) bool { return t.Name == name }) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return nil, fmt.Errorf("mcp: tools/list lacks the task tools %v", missing)
	}
	return tools, nil
}
