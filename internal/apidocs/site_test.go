// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package apidocs_test

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/apidocs"
)

const contract = `
openapi: 3.1.0
info: {title: test, version: 1.2.3}
servers:
  - url: /api/v1
tags:
  - name: chat
    description: Channels and messages.
  - name: schedule
    description: Messages for later.
paths:
  /channels/{channelId}/typing:
    post:
      operationId: sendTyping
      summary: Show that the caller types.
      tags: [chat]
      responses:
        "204": {description: Shown.}
  /channels/{channelId}/messages:
    parameters:
      - {name: channelId, in: path, required: true, schema: {type: string, format: uuid}}
    post:
      operationId: postMessage
      summary: Post a message; mention with <@id>.
      tags: [chat]
      x-permission: channel member
      x-channels: true
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: "#/components/schemas/NewMessage"}
      responses:
        "201":
          description: The message.
          content:
            application/json:
              schema: {$ref: "#/components/schemas/NewMessage"}
  /scheduled:
    get:
      operationId: listScheduled
      summary: List the scheduled messages.
      tags: [schedule]
      responses:
        "200": {description: The messages.}
components:
  schemas:
    NewMessage:
      type: object
      required: [markdown]
      properties:
        markdown: {type: string, description: "Text, {{ not a template }}"}
        silent: {type: boolean}
`

func load(t *testing.T, yaml string) *openapi3.T {
	t.Helper()
	loader := openapi3.NewLoader()
	loader.IncludeOrigin = true
	spec, err := loader.LoadFromData([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

// A tag's page holds a section per operation under the anchor of its
// name, in the contract's order, which names its request, scope and
// access and gives examples; contract text cannot open an element or an
// interpolation.
func TestBuildWritesATagsPage(t *testing.T) {
	site, err := apidocs.Build(load(t, contract))
	if err != nil {
		t.Fatal(err)
	}
	page := site.Pages["reference/api/chat.md"]
	for _, want := range []string{
		"outline: 2", "- `chat:write`", "| [postMessage](#postMessage) |",
		"## postMessage {#postMessage}", "mention with &lt;@id&gt;", "`POST /api/v1/channels/{channelId}/messages`", "scope `chat:write`",
		"also one limited to channels", "Who may call it: channel member", "[NewMessage](schemas.md#newmessage)",
		`"markdown": "text"`, "Authorization: Bearer $AIYORI_API_KEY",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
	if typing, post := strings.Index(page, "## sendTyping"), strings.Index(page, "## postMessage"); typing < 0 || typing > post {
		t.Errorf("sendTyping, first in the contract, is not first on the page:\n%s", page)
	}
	if strings.Contains(page, `"silent"`) {
		t.Errorf("an example holds an optional property:\n%s", page)
	}
	if strings.Contains(page, "listScheduled") {
		t.Errorf("the chat page holds another tag's operation:\n%s", page)
	}
	schemas := site.Pages["reference/api/schemas.md"]
	if !strings.Contains(schemas, "## NewMessage {#newmessage}") || !strings.Contains(schemas, "&#123;&#123; not a template &#125;&#125;") {
		t.Errorf("schemas:\n%s", schemas)
	}
	if strings.Contains(schemas, "```json") {
		t.Errorf("the schemas page repeats its tables as examples:\n%s", schemas)
	}
}

// Every page is in the sidebar.
func TestBuildPutsEveryPageInTheSidebar(t *testing.T) {
	site, err := apidocs.Build(load(t, contract))
	if err != nil {
		t.Fatal(err)
	}
	var links func([]apidocs.Item) map[string]bool
	links = func(items []apidocs.Item) map[string]bool {
		linked := map[string]bool{}
		for _, i := range items {
			linked[i.Link] = true
			maps.Copy(linked, links(i.Items))
		}
		return linked
	}
	linked := links(site.Sidebar)
	for p := range site.Pages {
		if route := "/" + strings.TrimSuffix(strings.TrimSuffix(p, ".md"), "index"); !linked[route] {
			t.Errorf("%s is not in the sidebar", route)
		}
	}
}

// An operation that would have an empty section fails the build.
func TestBuildRefusesWhatHasNoDescription(t *testing.T) {
	bare := strings.Replace(contract, "summary: Post a message; mention with <@id>.", "", 1)
	if _, err := apidocs.Build(load(t, bare)); err == nil || !strings.Contains(err.Error(), "postMessage: has no description") {
		t.Errorf("an operation without description: %v", err)
	}
}

// Write replaces what an earlier build of the site generated and leaves
// another site's pages.
func TestWriteReplacesTheGeneratedPages(t *testing.T) {
	docs := t.TempDir()
	stale, other := filepath.Join(docs, "reference/api/gone.md"), filepath.Join(docs, "reference/mcp/kept.md")
	for _, p := range []string{stale, other} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	site, err := apidocs.Build(load(t, contract))
	if err != nil {
		t.Fatal(err)
	}
	if err := apidocs.Write(docs, site); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("the stale page is still there: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("another site's page went: %v", err)
	}
	if _, err := os.Stat(filepath.Join(docs, apidocs.SidebarPath("api"))); err != nil {
		t.Error(err)
	}
}
