// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package mcpdocs writes what lists the MCP endpoint's tools, the
// modules' declared ones among them (module.MCPTool): llms.txt (make
// generate) and the documentation site's MCP page (make docs-check), one
// section per tool as tools/list shows it to a key that may call
// everything, linked to the operations it calls in the API reference
// beside it (apidocs). The mcp module's roles llms-txt and mcp-docs run
// them with every module's tools.
package mcpdocs

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/apidocs"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
	mcptools "github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi/tools"
)

// LLMsTxt is llms.txt from the contract and the task tools, the modules'
// among them.
func LLMsTxt(modules []module.MCPTool) (string, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return "", err
	}
	catalog, err := httpapi.Catalog(spec)
	if err != nil {
		return "", err
	}
	return httpapi.LLMsTxt(spec, catalog, mcptools.All(modules)), nil
}

// WriteLLMsTxt writes llms.txt to path.
func WriteLLMsTxt(path string, modules []module.MCPTool) error {
	text, err := LLMsTxt(modules)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o644) //nolint:gosec // a public file of the web app
}

// Write writes the MCP page into the docs directory.
func Write(ctx context.Context, docs string, modules []module.MCPTool) error {
	spec, err := api.GetSpec()
	if err != nil {
		return err
	}
	catalog, err := httpapi.Catalog(spec)
	if err != nil {
		return err
	}
	tools, err := listTools(ctx, catalog, mcptools.All(modules))
	if err != nil {
		return err
	}
	ops, err := apidocs.OperationTags(spec)
	if err != nil {
		return err
	}
	s, err := site(tools, ops)
	if err != nil {
		return err
	}
	return apidocs.Write(docs, s)
}

// surfaceTool is what a client of another release relies on of a tool:
// its name and schemas (ADR 0033).
type surfaceTool struct {
	Name string `json:"name"`
	// The schemas are decoded, so they are written with their keys in
	// order: a tool's schema from a map lists them in any.
	InputSchema  any `json:"inputSchema"`
	OutputSchema any `json:"outputSchema,omitempty"`
}

// WriteSurface writes the tools' names and schemas, by name, to path:
// the snapshot `make api-breaking` compares with the last release's
// (internal/changelog, Surface).
func WriteSurface(ctx context.Context, path string, modules []module.MCPTool) error {
	spec, err := api.GetSpec()
	if err != nil {
		return err
	}
	catalog, err := httpapi.Catalog(spec)
	if err != nil {
		return err
	}
	tools, err := listTools(ctx, catalog, mcptools.All(modules))
	if err != nil {
		return err
	}
	out := make([]surfaceTool, len(tools))
	for i, t := range tools {
		out[i].Name = t.Name
		if err := json.Unmarshal(t.InputSchema, &out[i].InputSchema); err != nil {
			return fmt.Errorf("MCP tool %s: %w", t.Name, err)
		}
		if len(t.OutputSchema) > 0 {
			if err := json.Unmarshal(t.OutputSchema, &out[i].OutputSchema); err != nil {
				return fmt.Errorf("MCP tool %s: %w", t.Name, err)
			}
		}
	}
	slices.SortFunc(out, func(a, b surfaceTool) int { return strings.Compare(a.Name, b.Name) })
	raw, err := json.Marshal(out, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644) //nolint:gosec // a file of the repository
}
