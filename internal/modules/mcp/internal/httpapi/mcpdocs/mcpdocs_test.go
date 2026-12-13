// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcpdocs

import (
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// The MCP endpoint gives one page with a section per tool, a module's
// among them, linked to the operations it calls.
func TestRunWritesThePage(t *testing.T) {
	docs := t.TempDir()
	if err := Write(t.Context(), docs, []module.MCPTool{acmeTool()}); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(docs, "reference/mcp/index.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "## acme_channels {#acme_channels}") {
		t.Errorf("a module's tool has no section:\n%s", page)
	}
	if !strings.Contains(string(page), "## send_message {#send_message}") || !strings.Contains(string(page), "[postMessage](../api/chat.md#postMessage)") {
		t.Errorf("send_message has no section that links the operation it calls:\n%s", page)
	}
}

// A listing that failed, is empty or lacks a task tool is an error, not an
// empty reference.
func TestListingFailuresAreErrors(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		body   string
	}{
		"status":    {500, `{}`},
		"rpc error": {200, `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"no such method"}}`},
		"no tools":  {200, `{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`},
		"not json":  {200, `event: message`},
	} {
		if _, err := decodeListing(c.status, []byte(c.body)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	tools, err := decodeListing(200, []byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"react","description":"React."}]}}`))
	if err != nil || len(tools) != 1 {
		t.Fatalf("%v %v", tools, err)
	}
	_, err = withNeeds(tools, map[string][]string{"react": {"addReaction"}, "send_message": {"postMessage"}})
	if err == nil || !strings.Contains(err.Error(), "send_message") {
		t.Errorf("a missing task tool: %v", err)
	}
	got, err := withNeeds([]Tool{{Name: "react"}}, map[string][]string{"react": {"addReaction"}})
	if err != nil || len(got[0].Needs) != 1 {
		t.Errorf("%v %v", got, err)
	}
}

func sendMessage() Tool {
	return Tool{Name: "send_message", Title: "Send a message", Description: "Post to a channel; mention with <@id>.",
		InputSchema: jsontext.Value(`{"type":"object","required":["text"],"properties":{"text":{"type":"string","description":"Markdown"}}}`),
		Needs:       []string{"postMessage"}}
}

// A tool's section names what it changes, links its operations and lists
// its arguments, its text kept from opening an element; the page's table
// links it, and a tool without a description fails.
func TestSiteWritesAToolsSection(t *testing.T) {
	s, err := site([]Tool{sendMessage()}, map[string]string{"postMessage": "chat"})
	if err != nil {
		t.Fatal(err)
	}
	page := s.Pages["reference/mcp/index.md"]
	for _, want := range []string{
		"| [send_message](#send_message) |", "## send_message {#send_message}", "mention with &lt;@id&gt;",
		"[postMessage](../api/chat.md#postMessage)", "| `text` | string | yes | Markdown |",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
	silent := sendMessage()
	silent.Description = ""
	if _, err := site([]Tool{silent}, nil); err == nil || !strings.Contains(err.Error(), "send_message: has no description") {
		t.Errorf("a tool without description: %v", err)
	}
}
