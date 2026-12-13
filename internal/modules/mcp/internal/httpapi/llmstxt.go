// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// LLMsTxtPath is where llms.txt is generated (make generate), relative to
// the repository; the web app serves it at /llms.txt.
const LLMsTxtPath = "web/public/llms.txt"

// LLMsTxt is llms.txt (llmstxt.org) for agents: how to reach Aiyori,
// the task tools of the MCP endpoint with their descriptions, then every
// operation of the API by tag, which call_api and HTTP reach.
func LLMsTxt(spec *openapi3.T, catalog []Tool, tasks Tasks) string {
	var b strings.Builder
	b.WriteString(`# Aiyori

> Team chat in which everything the web app does is in the API, so people,
> scripts and AI agents have the same capabilities. Agents call it through
> MCP or over HTTP with an API key.

- MCP: ` + "`POST " + Path + "`" + ` (Streamable HTTP, stateless, JSON answers)
  with ` + "`Authorization: Bearer aiyori_…`" + `. Its tools are tasks that take names
  (` + "`#general`, `@ada`" + `) or ids and answer compactly; ` + "`describe_api`" + ` and
  ` + "`call_api`" + ` reach every operation below. ` + "`tools/list`" + ` shows only what the
  key may call. A failed task names what is missing in ` + "`error`" + `.
- HTTP: the operations under ` + "`" + BasePath + "`" + `, with the same key. Through
  ` + "`call_api`" + ` an answer is the HTTP status and ` + "`body`" + ` (problem details when
  refused), ` + "`text`" + `, or a file in base64 as ` + "`content`" + `.
- A key carries scopes: ` + "`<tag>:read`" + ` for reading, ` + "`<tag>:write`" + ` for
  changing, and an admin's ` + "`<tag>:admin-read`" + ` and ` + "`<tag>:admin-write`" + ` for
  admin rights in that area only (listApiKeyScopes). A key limited
  to channels calls only the operations open to it, in its channels.
  What creates or restores access (keys, invitations, sessions,
  enabling an account) needs a browser session.

## MCP tools

`)
	o := newOps(catalog, nil, Settings{})
	for _, t := range tasks(o, slog.Default()) {
		if o.hasAll(t.Needs) {
			fmt.Fprintf(&b, "- `%s`: %s\n", t.Name, t.Description)
		}
	}
	descriptions := map[string]string{}
	for _, tag := range spec.Tags {
		descriptions[tag.Name] = tag.Description
	}
	tag := ""
	for _, t := range catalog {
		if t.Tag != tag {
			tag = t.Tag
			fmt.Fprintf(&b, "\n## API: %s\n\n%s\n\n", tag, descriptions[tag])
		}
		fmt.Fprintf(&b, "- `%s` (%s %s%s, %s): %s\n", t.Name, t.Method, BasePath, t.Path, t.Scope, t.Summary)
	}
	signedRoutes(&b, spec)
	return b.String()
}

// signedRoutes lists the routes other tools call without a key, each
// verified by its module (a token, a signature), which neither MCP nor
// call_api reaches.
func signedRoutes(b *strings.Builder, spec *openapi3.T) {
	b.WriteString("\n## Signed routes\n\n" +
		"For other tools, without a key: the module verifies the request by its token or signature. MCP and `call_api` do not reach them.\n\n")
	for _, e := range api.Endpoints(spec) {
		if e.Access == api.AccessSigned {
			fmt.Fprintf(b, "- `%s` (%s %s%s): %s\n", e.Extensions["operationId"], e.Method, BasePath, e.Path, e.Extensions["summary"])
		}
	}
}
