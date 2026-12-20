// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the mcp module's composition root
// (docs/adr/0018-feature-modules.md): it reads the contract's catalog and
// returns the MCP endpoint as the module's Endpoint, built on the api's
// operations, which the api mounts on the route of the module's fragment.
// Only the module list in internal/app imports it.
package wire

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi/mcpdocs"
	mcptools "github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi/tools"
)

// The endpoint's bounds. A file travels in base64 inside JSON and is held
// in memory several times over (raw, base64, the JSON around it, some
// 20 MiB for one of maxFile), so a tool call carries at most maxFile and
// larger files go over HTTP. At most maxTransfers such calls run at once
// (the endpoint's transfer slots), so files hold some 80 MiB at most.
// maxCalls bounds the operations of one tool call.
const (
	maxFile      = 5 << 20
	maxTransfers = 4
	maxCalls     = 20
	// roomForJSON is what a tool call or an answer holds beside its file,
	// as much as an ordinary request's body.
	roomForJSON = 64 << 10
)

// maxRequest bounds a tool call: the largest file in base64 and the JSON
// around it. It is the x-body-limit of the fragment's endpoint
// (module_test.go compares), which the api and the Caddyfile apply.
const maxRequest = (maxFile+2)/3*4 + roomForJSON

// maxAnswer bounds what one operation answers a tool call: the largest
// file and the JSON to spare.
const maxAnswer = maxFile + roomForJSON

// Module is the MCP endpoint; it keeps nothing. Its roles write what
// lists its tools with every module's (module.CommandCore.MCPTools),
// which only the binary knows.
func Module() module.Module {
	return module.Module{
		Name:      mcp.ModuleName,
		Configure: func(*module.Env) module.Build { return build },
		Commands: []module.Command{
			{
				Name: "llms-txt", Quiet: true,
				Usage: "write llms.txt, the API and the MCP tools for agents, to the file named (make generate)",
				Run: func(_ context.Context, _ *module.Env, core module.CommandCore, args []string) error {
					if len(args) != 1 {
						return errors.New("usage: llms-txt <file>")
					}
					return mcpdocs.WriteLLMsTxt(args[0], core.MCPTools)
				},
			},
			{
				Name: "mcp-surface", Quiet: true,
				Usage: "write the MCP tools' names and schemas, which make api-breaking compares with the last release's, to the file named (make generate)",
				Run: func(ctx context.Context, _ *module.Env, core module.CommandCore, args []string) error {
					if len(args) != 1 {
						return errors.New("usage: mcp-surface <file>")
					}
					return mcpdocs.WriteSurface(ctx, args[0], core.MCPTools)
				},
			},
			{
				Name: "mcp-docs", Quiet: true,
				Usage: "write the documentation site's MCP page into the docs directory named (make docs-check)",
				Run: func(ctx context.Context, _ *module.Env, core module.CommandCore, args []string) error {
					if len(args) != 1 {
						return errors.New("usage: mcp-docs <docs directory>")
					}
					return mcpdocs.Write(ctx, args[0], core.MCPTools)
				},
			},
		},
	}
}

func build(core module.Core) (module.Provides, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return module.Provides{}, err
	}
	tools, err := httpapi.Catalog(spec)
	if err != nil {
		return module.Provides{}, fmt.Errorf("MCP tools: %w", err)
	}
	return module.Provides{
		Personal: module.Personal{None: "the endpoint calls the API as the API key's account; it keeps nothing itself"},
		Endpoint: &module.Endpoint{
			Name: "the MCP endpoint",
			// Each operation of a tool call counts, the call itself not.
			PerCall: true,
			Serve: func(c module.Calls) (http.Handler, error) {
				return httpapi.New(tools, c.Operations, httpapi.Settings{
					Tasks:   mcptools.All(core.MCPTools),
					Version: c.Version, MaxAnswer: maxAnswer, MaxFile: maxFile, MaxTransfers: maxTransfers, MaxCalls: maxCalls,
					MaxRequest: maxRequest, OperationTimeout: c.Timeout, Allows: keyAllows, Open: c.Open, Limits: c.Limits, Logger: core.Logger,
					InsufficientScope: c.InsufficientScope,
				})
			},
		},
	}, nil
}

// keyAllows is what the api's scopes middleware checks of a key, for what
// the endpoint lists: the scope, and that an operation is open to a key
// limited to channels and to a guest's key.
func keyAllows(ctx context.Context, t httpapi.Tool) bool {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || p.Limited() && !t.Channels || p.Guest() && !t.Guests {
		return false
	}
	return slices.ContainsFunc(t.Scopes, p.Allows)
}
