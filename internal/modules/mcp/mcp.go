// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package mcp is the module of the MCP endpoint
// (docs/adr/0018-feature-modules.md): task tools that take names and
// answer compactly, the modules' assistant tools as they declare them
// (module.MCPTool), and describe_api and call_api over every operation of
// the contract, each call an operation's own request to the api's
// operations. The endpoint is in internal/httpapi; llms.txt and the
// documentation site's MCP page (internal/httpapi/mcpdocs, the binary's roles
// llms-txt and mcp-docs, which know every module) list the same tools, so
// every description has one source.
package mcp

//go:generate go run ../../../cmd/aiyori llms-txt ../../../web/public/llms.txt
//go:generate go run ../../../cmd/aiyori mcp-surface ../../../api/surface/mcp-tools.json

// ModuleName is the module's name: its fragment api/modules/mcp.yaml,
// which lists the endpoint (x-endpoints).
const ModuleName = "mcp"
